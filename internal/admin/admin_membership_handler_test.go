package admin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newMembershipRouter(handler *Handler, super bool, keyOrg, activeOrg uuid.UUID) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(web.AdminSuperAdminKey, super)
		if keyOrg != uuid.Nil {
			c.Set(web.ApiKeyOrganizationIDKey, keyOrg)
		}
		if activeOrg != uuid.Nil {
			c.Set(web.ActiveOrganizationIDKey, activeOrg)
		}
		c.Next()
	})
	router.GET("/admin/organizations/:id/admins", handler.ListOrganizationAdmins)
	router.POST("/admin/organizations/:id/admins", handler.CreateOrganizationAdmin)
	router.PUT("/admin/organizations/:id/admins/:admin_id", handler.UpdateOrganizationAdmin)
	router.DELETE("/admin/organizations/:id/admins/:admin_id", handler.DeleteOrganizationAdmin)
	return router
}

func membershipRequest(t *testing.T, router *gin.Engine, method, path, body string, want int) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != want {
		t.Fatalf("%s %s: status=%d, want %d: %s", method, path, recorder.Code, want, recorder.Body.String())
	}
	return recorder
}

func TestOwnerManagedOrganizationAdminMembershipAPI(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping admin membership PostgreSQL integration test")
	}
	ctx := context.Background()
	conn, dbName, admin, dsn := newMembershipTestDB(t, ctx)
	defer func() {
		_ = conn.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+dbName+`" WITH (FORCE)`)
		_ = admin.Close(ctx)
	}()
	execMembershipFile(t, ctx, conn, filepath.Join("..", "database", "testdata", "v1_3_tenancy_fixture.sql"))
	execMembershipFile(t, ctx, conn, filepath.Join("..", "..", "migrations", "20261227_add_organizations.sql"))
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	handler := NewHandler(repo, nil)

	org1 := uuid.MustParse(models.DefaultOrganizationID)
	org2 := uuid.New()
	if err := db.Create(&models.Organization{ID: org2, Name: "Other Organization"}).Error; err != nil {
		t.Fatal(err)
	}
	owner, err := repo.CreateOrgAdminAccount("sso-owner-1", "owner1@example.com", "hash", org1, orgRoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	member, err := repo.CreateOrgAdminAccount("sso-member-1", "member1@example.com", "hash", org2, orgRoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	superAdminID := uuid.MustParse("30000000-0000-0000-0000-000000000001")
	org1Router := newMembershipRouter(handler, false, org1, org1)
	superRouter := newMembershipRouter(handler, true, uuid.Nil, uuid.Nil)

	// A key bound to org1 can list its own members but gets 404 for another organisation.
	membershipRequest(t, org1Router, http.MethodGet, "/admin/organizations/"+org1.String()+"/admins", "", http.StatusOK)
	membershipRequest(t, org1Router, http.MethodGet, "/admin/organizations/"+org2.String()+"/admins", "", http.StatusNotFound)
	membershipRequest(t, org1Router, http.MethodPost, "/admin/organizations/"+org2.String()+"/admins",
		`{"admin_id":"`+member.ID.String()+`","role":"admin"}`, http.StatusNotFound)

	// The sole owner cannot be demoted or removed, even through an org-bound key.
	membershipRequest(t, org1Router, http.MethodPut, "/admin/organizations/"+org1.String()+"/admins/"+owner.ID.String(),
		`{"role":"admin"}`, http.StatusConflict)
	membershipRequest(t, org1Router, http.MethodDelete, "/admin/organizations/"+org1.String()+"/admins/"+owner.ID.String(), "", http.StatusConflict)

	// Add an existing admin; repeating the same role is idempotent, a conflicting role is not.
	addPath := "/admin/organizations/" + org1.String() + "/admins"
	membershipRequest(t, org1Router, http.MethodPost, addPath, `{"admin_id":"`+member.ID.String()+`","role":"admin"}`, http.StatusCreated)
	membershipRequest(t, org1Router, http.MethodPost, addPath, `{"admin_id":"`+member.ID.String()+`","role":"admin"}`, http.StatusOK)
	membershipRequest(t, org1Router, http.MethodPost, addPath, `{"admin_id":"`+member.ID.String()+`","role":"owner"}`, http.StatusConflict)
	membershipRequest(t, org1Router, http.MethodPut, "/admin/organizations/"+org1.String()+"/admins/"+member.ID.String(),
		`{"role":"owner"}`, http.StatusOK)
	membershipRequest(t, org1Router, http.MethodPut, "/admin/organizations/"+org1.String()+"/admins/"+owner.ID.String(),
		`{"role":"admin"}`, http.StatusOK)
	// member is now the last owner; removing them must be refused.
	membershipRequest(t, org1Router, http.MethodDelete, "/admin/organizations/"+org1.String()+"/admins/"+member.ID.String(), "", http.StatusConflict)

	// Removing an already-absent membership is idempotent.
	membershipRequest(t, org1Router, http.MethodDelete, "/admin/organizations/"+org1.String()+"/admins/"+owner.ID.String(), "", http.StatusNoContent)
	membershipRequest(t, org1Router, http.MethodDelete, "/admin/organizations/"+org1.String()+"/admins/"+owner.ID.String(), "", http.StatusNoContent)

	// An org-bound key cannot add a super-admin or create a super-admin account.
	membershipRequest(t, org1Router, http.MethodPost, addPath, `{"admin_id":"`+superAdminID.String()+`","role":"admin"}`, http.StatusBadRequest)
	createBody := `{"username":"new-org-admin","email":"new-org-admin@example.com","password":"a-long-enough-password","role":"admin"}`
	created := membershipRequest(t, org1Router, http.MethodPost, addPath, createBody, http.StatusCreated)
	if !strings.Contains(created.Body.String(), `"is_super_admin":false`) {
		t.Fatalf("new org admin response indicated super-admin: %s", created.Body.String())
	}
	createdAccount, err := repo.FindAdminAccountByIdentifier("new-org-admin")
	if err != nil || createdAccount.IsSuperAdmin {
		t.Fatalf("new org admin account=(%+v,%v), want non-super", createdAccount, err)
	}

	// Super-admin/global keys retain access to any organization.
	membershipRequest(t, superRouter, http.MethodGet, "/admin/organizations/"+org1.String()+"/admins", "", http.StatusOK)
	membershipRequest(t, superRouter, http.MethodGet, "/admin/organizations/"+org2.String()+"/admins", "", http.StatusOK)
}

func newMembershipTestDB(t *testing.T, ctx context.Context) (*pgx.Conn, string, *pgx.Conn, string) {
	t.Helper()
	admin := connectMembershipTestDB(t, ctx, "postgres")
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	dbName := "auth_admin_membership_test_" + hex.EncodeToString(random[:])
	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+dbName+`"`); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create admin membership test database: %v", err)
	}
	conn := connectMembershipTestDB(t, ctx, dbName)
	return conn, dbName, admin, membershipTestDSN(dbName)
}

func connectMembershipTestDB(t *testing.T, ctx context.Context, database string) *pgx.Conn {
	t.Helper()
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	u := &url.URL{Scheme: "postgres", Host: net.JoinHostPort(os.Getenv("DB_HOST"), port), Path: "/" + database}
	user := os.Getenv("DB_USER")
	pass := os.Getenv("DB_PASSWORD")
	if pass != "" {
		u.User = url.UserPassword(user, pass)
	} else {
		u.User = url.User(user)
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		t.Fatal(err)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func membershipTestDSN(database string) string {
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	u := &url.URL{Scheme: "postgres", Host: net.JoinHostPort(os.Getenv("DB_HOST"), port), Path: "/" + database}
	user := os.Getenv("DB_USER")
	pass := os.Getenv("DB_PASSWORD")
	if pass != "" {
		u.User = url.UserPassword(user, pass)
	} else {
		u.User = url.User(user)
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	return u.String()
}

func execMembershipFile(t *testing.T, ctx context.Context, conn *pgx.Conn, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, string(data)); err != nil {
		t.Fatalf("execute %s: %v", path, err)
	}
}
