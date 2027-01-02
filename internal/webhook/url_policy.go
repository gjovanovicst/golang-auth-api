package webhook

import (
	"net/http"
	"time"

	"github.com/gjovanovicst/auth_api/internal/outbound"
)

// webhookPolicy allows public http(s) receivers and the internal hosts that the operator lists
// in WEBHOOK_ALLOW_PRIVATE_HOSTS.
var webhookPolicy = outbound.Policy{Name: "webhook", AllowHostsEnv: "WEBHOOK_ALLOW_PRIVATE_HOSTS"}

func validateWebhookURL(rawURL string) error { return webhookPolicy.ValidateURL(rawURL) }

func newWebhookHTTPClient(timeout time.Duration) *http.Client { return webhookPolicy.Client(timeout) }
