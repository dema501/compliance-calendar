// Command orybootstrap provisions local dev Ory Kratos identities (coordinator + participant)
// and Ory Keto relation tuples for Study Alpha.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	defaultKratosAdminURL    = "http://localhost:4434"
	defaultKetoWriteURL      = "http://localhost:4467"
	defaultCoordinatorEmail  = "coordinator@alpha.local"
	defaultParticipantEmail  = "participant@alpha.local"
	defaultBootstrapPassword = "Password1!"
	defaultParticipantCode   = "A1001"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "orybootstrap error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	kratosAdmin := strings.TrimRight(envOr("KRATOS_ADMIN_URL", defaultKratosAdminURL), "/")
	ketoWrite := strings.TrimRight(envOr("KETO_WRITE_URL", defaultKetoWriteURL), "/")
	client := &http.Client{Timeout: 10 * time.Second}

	fmt.Printf("Waiting for Ory Kratos (%s) and Ory Keto (%s)...\n", kratosAdmin, ketoWrite)
	if err := waitReady(ctx, client, kratosAdmin+"/health/ready"); err != nil {
		return fmt.Errorf("kratos not ready: %w", err)
	}
	if err := waitReady(ctx, client, ketoWrite+"/health/ready"); err != nil {
		return fmt.Errorf("keto not ready: %w", err)
	}

	coordID, err := ensureKratosIdentity(ctx, client, kratosAdmin, defaultCoordinatorEmail, "Clinical", "Coordinator", "coordinator", defaultBootstrapPassword)
	if err != nil {
		return fmt.Errorf("ensure coordinator identity: %w", err)
	}
	partID, err := ensureKratosIdentity(ctx, client, kratosAdmin, defaultParticipantEmail, "Study", "Participant", "participant", defaultBootstrapPassword)
	if err != nil {
		return fmt.Errorf("ensure participant identity: %w", err)
	}

	tuples := []map[string]any{
		{"namespace": "Study", "object": "alpha", "relation": "admins", "subject_id": coordID},
		{"namespace": "Site", "object": "alpha/site-1", "relation": "study", "subject_set": map[string]string{"namespace": "Study", "object": "alpha", "relation": ""}},
		{"namespace": "Site", "object": "alpha/site-2", "relation": "study", "subject_set": map[string]string{"namespace": "Study", "object": "alpha", "relation": ""}},
		{"namespace": "Site", "object": "alpha/site-3", "relation": "study", "subject_set": map[string]string{"namespace": "Study", "object": "alpha", "relation": ""}},
		{"namespace": "Study", "object": "alpha", "relation": "participants", "subject_id": partID},
		{"namespace": "Participant", "object": "alpha/" + defaultParticipantCode, "relation": "owner", "subject_id": partID},
	}

	for _, tuple := range tuples {
		if err := putKetoTuple(ctx, client, ketoWrite, tuple); err != nil {
			return fmt.Errorf("put keto tuple %v: %w", tuple, err)
		}
	}

	fmt.Println("Ory Kratos + Keto bootstrap complete!")
	fmt.Printf("  Coordinator Login: %s (Password: %s) — id=%s (all sites + Switch participant)\n", defaultCoordinatorEmail, defaultBootstrapPassword, coordID)
	fmt.Printf("  Participant Login: %s (Password: %s) — id=%s (%s only, switcher hidden)\n", defaultParticipantEmail, defaultBootstrapPassword, partID, defaultParticipantCode)
	return nil
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func waitReady(ctx context.Context, client *http.Client, url string) error {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err == nil {
			resp, doErr := client.Do(req)
			if doErr == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func ensureKratosIdentity(ctx context.Context, client *http.Client, adminURL, email, first, last, role, password string) (string, error) {
	// Check existing identities first for idempotency.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, adminURL+"/admin/identities?per_page=100", nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		var list []struct {
			ID     string `json:"id"`
			Traits struct {
				Email string `json:"email"`
			} `json:"traits"`
		}
		if json.Unmarshal(raw, &list) == nil {
			for _, id := range list {
				if strings.EqualFold(id.Traits.Email, email) {
					return id.ID, nil
				}
			}
		}
	}

	body, err := json.Marshal(map[string]any{
		"schema_id": "default",
		"traits": map[string]any{
			"email": email,
			"name":  map[string]string{"first": first, "last": last},
			"role":  role,
		},
		"credentials": map[string]any{
			"password": map[string]any{
				"config": map[string]string{"password": password},
			},
		},
	})
	if err != nil {
		return "", err
	}

	createReq, err := http.NewRequestWithContext(ctx, http.MethodPost, adminURL+"/admin/identities", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	createReq.Header.Set("Content-Type", "application/json")
	createResp, err := client.Do(createReq)
	if err != nil {
		return "", err
	}
	createRaw, _ := io.ReadAll(createResp.Body)
	_ = createResp.Body.Close()

	if createResp.StatusCode >= 300 {
		return "", fmt.Errorf("POST /admin/identities -> %d: %s", createResp.StatusCode, strings.TrimSpace(string(createRaw)))
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(createRaw, &created); err != nil {
		return "", err
	}
	return created.ID, nil
}

func putKetoTuple(ctx context.Context, client *http.Client, writeURL string, tuple map[string]any) error {
	body, err := json.Marshal(tuple)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, writeURL+"/admin/relation-tuples", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusConflict {
		return fmt.Errorf("PUT /admin/relation-tuples -> %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}
