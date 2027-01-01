package samlidp

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/internal/redis/redistest"
	"github.com/google/uuid"
)

func (e *samlSSOEnv) setSPEnabled(t *testing.T, enabled bool) {
	t.Helper()
	if _, err := e.service.UpdateServiceProvider(context.Background(), e.appID, e.spRegistration.ID, ServiceProviderInput{
		Name: e.spRegistration.Name, MetadataXML: e.spRegistration.MetadataXML, Enabled: &enabled,
	}); err != nil {
		t.Fatal(err)
	}
}

func assertRefusedSSO(t *testing.T, code int, body string) {
	t.Helper()
	if code != http.StatusBadRequest || strings.Contains(body, `name="SAMLResponse"`) {
		t.Fatalf("status=%d, want 400 without an assertion; body=%s", code, body)
	}
}

func TestSAMLSSORejectsStaleAuthnRequest(t *testing.T) {
	for name, issued := range map[string]time.Time{
		"old":    time.Now().Add(-time.Hour),
		"future": time.Now().Add(time.Hour),
	} {
		t.Run(name, func(t *testing.T) {
			env := newSAMLTESTEnv(t)
			request, err := env.sp.MakeAuthenticationRequest(
				env.sp.GetSSOBindingLocation(saml.HTTPRedirectBinding), saml.HTTPRedirectBinding, saml.HTTPPostBinding)
			if err != nil {
				t.Fatal(err)
			}
			request.IssueInstant = issued
			target, err := request.Redirect("relay", env.sp)
			if err != nil {
				t.Fatal(err)
			}
			recorder := env.get(target.RequestURI(), nil)
			assertRefusedSSO(t, recorder.Code, recorder.Body.String())
		})
	}
}

func TestSAMLLoginStopsWhenConfigurationIsDisabledMidFlow(t *testing.T) {
	t.Run("service provider", func(t *testing.T) {
		env := newSAMLTESTEnv(t)
		_, state, cookie := env.startLogin(t, env.sp, "relay")
		env.setSPEnabled(t, false)
		recorder := env.complete(t, state, cookie)
		assertRefusedSSO(t, recorder.Code, recorder.Body.String())
	})
	t.Run("identity provider", func(t *testing.T) {
		env := newSAMLTESTEnv(t)
		target := env.ssoURL(t)
		_, state, cookie := env.startLogin(t, env.sp, "relay")
		if _, err := env.service.UpdateConfig(context.Background(), env.appID, false, ""); err != nil {
			t.Fatal(err)
		}
		recorder := env.complete(t, state, cookie)
		assertRefusedSSO(t, recorder.Code, recorder.Body.String())
		recorder = env.get(target, nil)
		assertRefusedSSO(t, recorder.Code, recorder.Body.String())
	})
}

func TestSAMLServiceProviderIsNotKnownToAnotherApplication(t *testing.T) {
	env := newSAMLTESTEnv(t)
	otherApp := uuid.New()
	if _, err := env.service.UpdateConfig(context.Background(), otherApp, true, ""); err != nil {
		t.Fatal(err)
	}
	recorder := env.get(strings.Replace(env.ssoURL(t), env.appID.String(), otherApp.String(), 1), nil)
	assertRefusedSSO(t, recorder.Code, recorder.Body.String())
}

func TestSAMLAssertionHasNoClientAddress(t *testing.T) {
	env := newSAMLTESTEnv(t)
	requestID, response, relayState := env.loginResponse(t)
	assertion, _ := parseSAMLResponse(t, env.sp, requestID, response, relayState)
	if address := assertion.Subject.SubjectConfirmations[0].SubjectConfirmationData.Address; address != "" {
		t.Fatalf("assertion carries the address %q of the API's peer", address)
	}
}

func TestSAMLSLORejectsUntrustedRequests(t *testing.T) {
	refused := func(t *testing.T, env *samlSSOEnv, target string) {
		t.Helper()
		if recorder := env.get(target, nil); recorder.Code != http.StatusBadRequest {
			t.Fatalf("status=%d location=%q, want 400", recorder.Code, recorder.Header().Get("Location"))
		}
	}
	t.Run("unsigned", func(t *testing.T) {
		env := newSAMLTESTEnv(t)
		path, query, _ := strings.Cut(env.sloURL(t), "?")
		var unsigned []string
		for _, parameter := range strings.Split(query, "&") {
			if !strings.HasPrefix(parameter, "Signature=") && !strings.HasPrefix(parameter, "SigAlg=") {
				unsigned = append(unsigned, parameter)
			}
		}
		refused(t, env, path+"?"+strings.Join(unsigned, "&"))
	})
	t.Run("signed by another key", func(t *testing.T) {
		env := newSAMLTESTEnv(t)
		other, err := env.service.generateKeyMaterial()
		if err != nil {
			t.Fatal(err)
		}
		env.sp.Key, env.sp.Certificate = other.PrivateKey, other.Cert
		refused(t, env, env.sloURL(t))
	})
	t.Run("disabled service provider", func(t *testing.T) {
		env := newSAMLTESTEnv(t)
		env.setSPEnabled(t, false)
		refused(t, env, env.sloURL(t))
	})
}

// An application's SAML IdP can be registered as an organisation provider of the same
// deployment. Issuing the assertion must not use up its one acceptance by the SP side.
func TestIssuedAssertionIDCanBeAcceptedOnceByTheServiceProviderSide(t *testing.T) {
	redistest.Connect(t)
	id, expires := uuid.NewString(), time.Now().Add(time.Minute)
	if err := NewRedisReplayCache().Consume(id, expires); err != nil {
		t.Fatal(err)
	}
	if err := NewRedisReplayCache().Consume(id, expires); err == nil {
		t.Fatal("the IdP issued the same assertion ID twice")
	}
	if err := orgsso.NewRedisSAMLReplayCache().Consume(id, expires); err != nil {
		t.Fatalf("first acceptance: %v", err)
	}
	if err := orgsso.NewRedisSAMLReplayCache().Consume(id, expires); err == nil {
		t.Fatal("assertion was accepted twice")
	}
}
