// Package firebase は、Firebase Authentication の IDトークンを検証する（domain.AuthVerifier の実装）。
package firebase

import (
	"context"
	"fmt"

	fb "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// Verifier は Firebase Admin SDK で IDトークンを検証する。
type Verifier struct {
	client *auth.Client
}

// NewVerifier を作る。projectID は Firebase のプロジェクトID（GCP と同じ）。
func NewVerifier(ctx context.Context, projectID string) (*Verifier, error) {
	app, err := fb.NewApp(ctx, &fb.Config{ProjectID: projectID})
	if err != nil {
		return nil, fmt.Errorf("firebase app: %w", err)
	}
	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("firebase auth: %w", err)
	}
	return &Verifier{client: client}, nil
}

// VerifyIDToken は、トークンの署名・期限・発行先を確かめ、ログインした人を返す。
func (v *Verifier) VerifyIDToken(ctx context.Context, token string) (domain.AuthIdentity, error) {
	t, err := v.client.VerifyIDToken(ctx, token)
	if err != nil {
		return domain.AuthIdentity{}, err
	}
	email, _ := t.Claims["email"].(string)
	verified, _ := t.Claims["email_verified"].(bool)
	return domain.AuthIdentity{FirebaseUID: t.UID, Email: email, EmailVerified: verified}, nil
}
