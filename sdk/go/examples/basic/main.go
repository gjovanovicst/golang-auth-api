// Command basic walks the SDK through the lifecycle a normal application uses.
//
// It expects a running API and an application, for example the compose dev stack:
//
//	make docker-dev
//	cd sdk/go && go run ./examples/basic
//
// Everything is configurable through AUTH_API_URL, AUTH_API_APP_ID,
// AUTH_API_EMAIL and AUTH_API_PASSWORD.
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/gjovanovicst/golang-auth-api/sdk/go/authapi"
)

func main() {
	client, err := authapi.New(
		env("AUTH_API_URL", "http://localhost:8080"),
		env("AUTH_API_APP_ID", "00000000-0000-0000-0000-000000000001"),
		authapi.WithTimeout(15*time.Second),
	)
	if err != nil {
		log.Fatalf("client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	email := env("AUTH_API_EMAIL", "sdk-example@example.com")
	password := env("AUTH_API_PASSWORD", "Str0ng!Passw0rd")

	// Registering twice is not an error for this example.
	if err := client.Register(ctx, email, password); err != nil {
		if !authapi.IsStatus(err, 409) {
			log.Fatalf("register: %v", err)
		}
		log.Println("account already exists, continuing")
	}

	result, err := client.Login(ctx, email, password)
	if authapi.IsStatus(err, 403) {
		log.Println("the account is not verified yet; open the verification link and run again")
		return
	}
	if err != nil {
		log.Fatalf("login: %v", err)
	}
	if result.Challenge != nil {
		log.Printf("2FA required (method %s); call Verify2FALogin with a code to finish", result.Challenge.Method)
		return
	}

	user, err := client.Profile(ctx)
	if err != nil {
		log.Fatalf("profile: %v", err)
	}
	log.Printf("logged in as %s (verified: %v, 2FA: %v)", user.Email, user.EmailVerified, user.TwoFAEnabled)

	if tokens, ok := client.Tokens(); ok && !tokens.ExpiresAt.IsZero() {
		log.Printf("access token expires at %s", tokens.ExpiresAt.Format(time.RFC3339))
	}

	if err := client.Logout(ctx); err != nil {
		log.Fatalf("logout: %v", err)
	}
	log.Println("logged out; the token store is empty again")
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
