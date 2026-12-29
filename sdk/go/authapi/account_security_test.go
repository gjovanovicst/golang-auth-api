package authapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestTwoFASettingsAndBackupEmail(t *testing.T) {
	seen := map[string]map[string]any{}
	observed := map[string]bool{}
	var verifyAuth string
	client := authenticatedTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		observed[key] = true
		if r.Body != nil && r.Method != http.MethodGet {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seen[key] = body
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/2fa/disable":
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "disabled"})
		case r.Method == http.MethodPost && r.URL.Path == "/2fa/recovery-codes":
			_ = json.NewEncoder(w).Encode(map[string]any{"recovery_codes": []string{"new-1", "new-2"}})
		case r.Method == http.MethodPost && (r.URL.Path == "/2fa/email/enable" || r.URL.Path == "/2fa/sms/enable" || r.URL.Path == "/2fa/backup-email/enable"):
			_ = json.NewEncoder(w).Encode(map[string]any{"recovery_codes": []string{"code-1"}})
		case r.Method == http.MethodGet && r.URL.Path == "/2fa/backup-email/status":
			verifyAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(map[string]any{"backup_email": "backup@example.com", "verified": true, "pending_email": "pending@example.com"})
		case r.Method == http.MethodGet && r.URL.Path == "/2fa/backup-email/verify":
			if r.URL.Query().Get("token") != "verify-token" {
				t.Errorf("token = %q", r.URL.Query().Get("token"))
			}
			verifyAuth = r.Header.Get("Authorization")
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "verified"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "ok"})
		}
	})

	if err := client.Disable2FA(context.Background(), "123456"); err != nil {
		t.Fatalf("Disable2FA: %v", err)
	}
	if seen["POST /2fa/disable"]["code"] != "123456" {
		t.Fatalf("disable body = %#v", seen["POST /2fa/disable"])
	}
	if err := client.Disable2FA(context.Background()); err == nil {
		t.Fatal("missing 2FA code must fail before the request")
	}

	codes, err := client.GenerateRecoveryCodes(context.Background(), "654321")
	if err != nil || len(codes) != 2 {
		t.Fatalf("GenerateRecoveryCodes = %#v, %v", codes, err)
	}
	if seen["POST /2fa/recovery-codes"]["code"] != "654321" {
		t.Fatalf("recovery body = %#v", seen["POST /2fa/recovery-codes"])
	}
	for _, tc := range []struct {
		name string
		call func(context.Context) ([]string, error)
		path string
	}{
		{"email", client.EnableEmail2FA, "/2fa/email/enable"},
		{"sms", client.EnableSMS2FA, "/2fa/sms/enable"},
		{"backup", client.EnableBackupEmail2FA, "/2fa/backup-email/enable"},
	} {
		codes, err := tc.call(context.Background())
		if err != nil || len(codes) != 1 {
			t.Fatalf("%s 2FA = %#v, %v", tc.name, codes, err)
		}
		if !observed["POST "+tc.path] {
			t.Fatalf("%s 2FA request not observed", tc.name)
		}
	}
	if err := client.DisableBackupEmail2FA(context.Background()); err != nil {
		t.Fatalf("DisableBackupEmail2FA: %v", err)
	}
	if err := client.AddBackupEmail(context.Background(), "backup@example.com"); err != nil {
		t.Fatalf("AddBackupEmail: %v", err)
	}
	if seen["POST /2fa/backup-email"]["backup_email"] != "backup@example.com" {
		t.Fatalf("backup email body = %#v", seen["POST /2fa/backup-email"])
	}
	if err := client.VerifyBackupEmail(context.Background(), "verify-token"); err != nil {
		t.Fatalf("VerifyBackupEmail: %v", err)
	}
	if verifyAuth != "" {
		t.Fatalf("public backup-email verification must not require/emit a bearer token, got %q", verifyAuth)
	}
	if err := client.RemoveBackupEmail(context.Background()); err != nil {
		t.Fatalf("RemoveBackupEmail: %v", err)
	}
	status, err := client.BackupEmailStatus(context.Background())
	if err != nil {
		t.Fatalf("BackupEmailStatus: %v", err)
	}
	if status.BackupEmail != "backup@example.com" || !status.Verified || status.PendingEmail != "pending@example.com" {
		t.Fatalf("backup status = %+v", status)
	}
}

func TestPhoneAndTrustedDevices(t *testing.T) {
	seen := map[string]map[string]any{}
	var revoked []string
	client := authenticatedTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		if r.Body != nil && r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seen[key] = body
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/phone/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"phone_number": "+12125551234", "verified": true})
		case r.Method == http.MethodGet && r.URL.Path == "/2fa/trusted-devices":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"devices": []map[string]any{{"id": "device-1", "name": "Laptop"}},
			})
		default:
			if r.Method == http.MethodDelete {
				revoked = append(revoked, r.URL.Path)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "ok"})
		}
	})

	if err := client.AddPhone(context.Background(), "+12125551234"); err != nil {
		t.Fatalf("AddPhone: %v", err)
	}
	if seen["POST /phone"]["phone_number"] != "+12125551234" {
		t.Fatalf("phone body = %#v", seen["POST /phone"])
	}
	if err := client.VerifyPhone(context.Background(), "123456"); err != nil {
		t.Fatalf("VerifyPhone: %v", err)
	}
	if seen["POST /phone/verify"]["code"] != "123456" {
		t.Fatalf("verify phone body = %#v", seen["POST /phone/verify"])
	}
	status, err := client.PhoneStatus(context.Background())
	if err != nil || status.PhoneNumber != "+12125551234" || !status.Verified {
		t.Fatalf("PhoneStatus = %+v, %v", status, err)
	}
	if err := client.RemovePhone(context.Background()); err != nil {
		t.Fatalf("RemovePhone: %v", err)
	}

	devices, err := client.TrustedDevices(context.Background())
	if err != nil || len(devices) != 1 || devices[0].Name != "Laptop" {
		t.Fatalf("TrustedDevices = %+v, %v", devices, err)
	}
	if err := client.RevokeTrustedDevice(context.Background(), "device-1"); err != nil {
		t.Fatalf("RevokeTrustedDevice: %v", err)
	}
	if err := client.RevokeAllTrustedDevices(context.Background()); err != nil {
		t.Fatalf("RevokeAllTrustedDevices: %v", err)
	}
	if len(revoked) < 3 || revoked[len(revoked)-2] != "/2fa/trusted-devices/device-1" || revoked[len(revoked)-1] != "/2fa/trusted-devices" {
		t.Fatalf("device revocations = %#v", revoked)
	}
	if err := client.RevokeTrustedDevice(context.Background(), ""); err == nil {
		t.Fatal("empty device ID must fail")
	}
}
