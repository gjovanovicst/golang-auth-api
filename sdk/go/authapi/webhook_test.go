package authapi

import "testing"

func TestWebhookSignatureVector(t *testing.T) {
	const (
		secret  = "whsec_test_secret"
		payload = `{"id":"evt_1","type":"user.registered"}`
		want    = "sha256=aadea9440217331e89af319cd26879b445820d279577cff5965d77ca2ec14ab9"
	)
	if got := SignWebhookPayload(secret, []byte(payload)); got != want {
		t.Fatalf("SignWebhookPayload = %q, want %q", got, want)
	}
	if !VerifyWebhookSignature(secret, []byte(payload), want) {
		t.Fatal("expected valid signature to verify")
	}
	if !VerifyWebhookSignature(secret, []byte(payload), "sha256=AADEA9440217331E89AF319CD26879B445820D279577CFF5965D77CA2EC14AB9") {
		t.Fatal("expected uppercase hex signature to verify")
	}
	if VerifyWebhookSignature(secret, []byte(payload+" "), want) {
		t.Fatal("modified payload must not verify")
	}
	if VerifyWebhookSignature(secret, []byte(payload), "sha1="+want[len(WebhookSignaturePrefix):]) {
		t.Fatal("wrong prefix must not verify")
	}
	if VerifyWebhookSignature(secret, []byte(payload), "sha256=zz") {
		t.Fatal("malformed signature must not verify")
	}
	if VerifyWebhookSignature("", []byte(payload), want) {
		t.Fatal("empty secret must not verify")
	}
	if VerifyWebhookSignature(secret, []byte(payload), "") {
		t.Fatal("empty signature must not verify")
	}
}
