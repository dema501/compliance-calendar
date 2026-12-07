// Command authbootstrap provisions local dev ZITADEL (OIDC PKCE app + coordinator user)
// and OpenFGA (store, authorization model, and Study Alpha tuples over gRPC), writing
// the resulting environment variables to /tmp/compliance-calendar.env.auth (0600).
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

const (
	defaultZitadelURL        = "http://localhost:8085"
	defaultZitadelPATFile    = "/tmp/zitadel-bootstrap/admin.pat"
	defaultOpenFGAAddr       = "localhost:8081"
	defaultOpenFGAToken      = "dev-openfga-preshared-key"
	defaultEnvOut            = "/tmp/compliance-calendar.env.auth"
	defaultRedirectURL       = "http://localhost:3000/auth/callback"
	defaultPostLogoutURL     = "http://localhost:3000/"
	defaultProjectName       = "compliance-calendar"
	defaultAppName           = "compliance-bff"
	defaultBootstrapUser     = "coordinator@alpha.local"
	defaultParticipantUser   = "participant@alpha.local"
	defaultParticipantCode   = "A1001"
	defaultBootstrapPassword = "Password1!"
	defaultCookieSecretLen   = 32
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := run(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "authbootstrap error: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	zitadelURL := strings.TrimRight(envOr("ZITADEL_URL", defaultZitadelURL), "/")
	patFile := envOr("ZITADEL_PAT_FILE", defaultZitadelPATFile)
	fgaAddr := envOr("OPENFGA_GRPC_ADDR", defaultOpenFGAAddr)
	fgaToken := envOr("OPENFGA_API_TOKEN", defaultOpenFGAToken)
	envOut := envOr("ENV_OUT", defaultEnvOut)
	loginUser := envOr("ZITADEL_LOGIN_USER", defaultBootstrapUser)

	httpClient := &http.Client{Timeout: 10 * time.Second}

	fmt.Printf("Waiting for ZITADEL at %s and PAT at %s...\n", zitadelURL, patFile)
	pat, err := waitForZitadelAndPAT(ctx, httpClient, zitadelURL, patFile)
	if err != nil {
		return err
	}

	zc := &zitadelClient{baseURL: zitadelURL, pat: pat, http: httpClient}
	projectID, err := zc.ensureProject(ctx, defaultProjectName)
	if err != nil {
		return fmt.Errorf("ensure zitadel project: %w", err)
	}
	if err := zc.ensureProjectRole(ctx, projectID, "coordinator", "Clinical Coordinator"); err != nil {
		return fmt.Errorf("ensure zitadel coordinator role: %w", err)
	}
	if err := zc.ensureProjectRole(ctx, projectID, "participant", "Study Participant"); err != nil {
		return fmt.Errorf("ensure zitadel participant role: %w", err)
	}
	clientID, clientSecret, err := zc.ensureOIDCApp(ctx, projectID, defaultAppName)
	if err != nil {
		return fmt.Errorf("ensure zitadel oidc app: %w", err)
	}
	userID, err := zc.findHumanUserID(ctx, loginUser)
	if err != nil {
		return fmt.Errorf("find zitadel human user %q: %w", loginUser, err)
	}
	if err := zc.ensureUserGrant(ctx, userID, projectID, []string{"coordinator"}); err != nil {
		return fmt.Errorf("ensure zitadel coordinator grant: %w", err)
	}
	participantUserID, err := zc.ensureHumanUser(ctx, defaultParticipantUser, "Study", "Participant", defaultBootstrapPassword)
	if err != nil {
		return fmt.Errorf("ensure zitadel participant user: %w", err)
	}
	if err := zc.ensureUserGrant(ctx, participantUserID, projectID, []string{"participant"}); err != nil {
		return fmt.Errorf("ensure zitadel participant grant: %w", err)
	}

	fmt.Printf("Configuring OpenFGA at %s for coordinator user:%s and participant user:%s...\n", fgaAddr, userID, participantUserID)
	storeID, modelID, err := bootstrapOpenFGA(ctx, fgaAddr, fgaToken, userID, participantUserID)
	if err != nil {
		return fmt.Errorf("bootstrap openfga: %w", err)
	}

	cookieSecret, err := randomHex(defaultCookieSecretLen)
	if err != nil {
		return fmt.Errorf("generate cookie secret: %w", err)
	}

	envContent := strings.Join([]string{
		fmt.Sprintf("export AUTH_ISSUER=%q", zitadelURL),
		fmt.Sprintf("export AUTH_INTERNAL_URL=%q", "http://zitadel:8085"),
		fmt.Sprintf("export AUTH_CLIENT_ID=%q", clientID),
		fmt.Sprintf("export AUTH_CLIENT_SECRET=%q", clientSecret),
		fmt.Sprintf("export AUTH_REDIRECT_URL=%q", defaultRedirectURL),
		fmt.Sprintf("export AUTH_COOKIE_SECRET=%q", cookieSecret),
		fmt.Sprintf("export AUTH_COOKIE_SECURE=%q", "false"),
		fmt.Sprintf("export OPENFGA_GRPC_ADDR=%q", "openfga:8081"),
		fmt.Sprintf("export OPENFGA_STORE_ID=%q", storeID),
		fmt.Sprintf("export OPENFGA_MODEL_ID=%q", modelID),
		fmt.Sprintf("export OPENFGA_API_TOKEN=%q", fgaToken),
		"",
	}, "\n")

	if err := os.MkdirAll(filepath.Dir(envOut), 0o700); err != nil {
		return fmt.Errorf("create env output dir: %w", err)
	}
	if err := os.WriteFile(envOut, []byte(envContent), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", envOut, err)
	}

	fmt.Printf("Auth bootstrap complete! Env written to %s\n", envOut)
	fmt.Printf("  Coordinator Login: %s (Password: %s) — all sites + Switch participant\n", loginUser, defaultBootstrapPassword)
	fmt.Printf("  Participant Login: %s (Password: %s) — %s only, switcher hidden\n", defaultParticipantUser, defaultBootstrapPassword, defaultParticipantCode)
	fmt.Printf("  OpenFGA Store: %s  Model: %s\n", storeID, modelID)
	return nil
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func waitForZitadelAndPAT(ctx context.Context, client *http.Client, baseURL, patFile string) (string, error) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		if pat, ok := tryReadyAndPAT(ctx, client, baseURL, patFile); ok {
			return pat, nil
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("timed out waiting for ZITADEL readiness and PAT %s: %w", patFile, ctx.Err())
		case <-ticker.C:
		}
	}
}

func tryReadyAndPAT(ctx context.Context, client *http.Client, baseURL, patFile string) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/debug/ready", nil)
	if err != nil {
		return "", false
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", false
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	// #nosec G304 -- local dev bootstrap reads caller-configured PAT file path
	data, err := os.ReadFile(patFile)
	if err != nil {
		return "", false
	}
	pat := strings.TrimSpace(string(data))
	if pat == "" {
		return "", false
	}
	// Verify the management gRPC-gateway is also ready (not just /debug/ready).
	probeReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/management/v1/projects/_search", strings.NewReader(`{}`))
	if err != nil {
		return "", false
	}
	probeReq.Header.Set("Authorization", "Bearer "+pat)
	probeReq.Header.Set("Content-Type", "application/json")
	probeResp, err := client.Do(probeReq)
	if err != nil {
		return "", false
	}
	_ = probeResp.Body.Close()
	if probeResp.StatusCode != http.StatusOK {
		return "", false
	}
	return pat, true
}

type zitadelClient struct {
	baseURL string
	pat     string
	http    *http.Client
}

func (z *zitadelClient) doJSON(ctx context.Context, method, path string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, z.baseURL+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+z.pat)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := z.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Errorf("zitadel %s %s -> %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode %s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

func (z *zitadelClient) ensureProject(ctx context.Context, name string) (string, error) {
	var searchResp struct {
		Result []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"result"`
	}
	_, err := z.doJSON(ctx, http.MethodPost, "/management/v1/projects/_search", map[string]any{
		"queries": []map[string]any{
			{"nameQuery": map[string]any{"name": name, "method": "TEXT_QUERY_METHOD_EQUALS"}},
		},
	}, &searchResp)
	if err != nil {
		return "", err
	}
	if len(searchResp.Result) > 0 {
		return searchResp.Result[0].ID, nil
	}

	var createResp struct {
		ID string `json:"id"`
	}
	_, err = z.doJSON(ctx, http.MethodPost, "/management/v1/projects", map[string]any{
		"name":                 name,
		"projectRoleAssertion": true,
	}, &createResp)
	if err != nil {
		return "", err
	}
	return createResp.ID, nil
}

func (z *zitadelClient) ensureProjectRole(ctx context.Context, projectID, key, displayName string) error {
	status, err := z.doJSON(ctx, http.MethodPost, "/management/v1/projects/"+projectID+"/roles", map[string]any{
		"roleKey":     key,
		"displayName": displayName,
	}, nil)
	if err != nil && status != http.StatusConflict {
		return err
	}
	return nil
}

func (z *zitadelClient) ensureOIDCApp(ctx context.Context, projectID, appName string) (string, string, error) {
	var searchResp struct {
		Result []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			OIDCConfig struct {
				ClientID string `json:"clientId"`
			} `json:"oidcConfig"`
		} `json:"result"`
	}
	_, err := z.doJSON(ctx, http.MethodPost, "/management/v1/projects/"+projectID+"/apps/_search", map[string]any{
		"queries": []map[string]any{
			{"nameQuery": map[string]any{"name": appName, "method": "TEXT_QUERY_METHOD_EQUALS"}},
		},
	}, &searchResp)
	if err != nil {
		return "", "", err
	}
	if len(searchResp.Result) > 0 {
		app := searchResp.Result[0]
		var regenResp struct {
			ClientSecret string `json:"clientSecret"`
		}
		_, err = z.doJSON(ctx, http.MethodPost, "/management/v1/projects/"+projectID+"/apps/"+app.ID+"/oidc_config/_generate_client_secret", map[string]any{}, &regenResp)
		if err != nil {
			return "", "", err
		}
		return app.OIDCConfig.ClientID, regenResp.ClientSecret, nil
	}

	var createResp struct {
		AppID        string `json:"appId"`
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	_, err = z.doJSON(ctx, http.MethodPost, "/management/v1/projects/"+projectID+"/apps/oidc", map[string]any{
		"name":                     appName,
		"redirectUris":             []string{defaultRedirectURL},
		"postLogoutRedirectUris":   []string{defaultPostLogoutURL},
		"responseTypes":            []string{"OIDC_RESPONSE_TYPE_CODE"},
		"grantTypes":               []string{"OIDC_GRANT_TYPE_AUTHORIZATION_CODE"},
		"appType":                  "OIDC_APP_TYPE_WEB",
		"authMethodType":           "OIDC_AUTH_METHOD_TYPE_BASIC",
		"devMode":                  true,
		"idTokenRoleAssertion":     true,
		"idTokenUserinfoAssertion": true,
	}, &createResp)
	if err != nil {
		return "", "", err
	}
	return createResp.ClientID, createResp.ClientSecret, nil
}

func (z *zitadelClient) findHumanUserID(ctx context.Context, username string) (string, error) {
	var searchResp struct {
		Result []struct {
			ID       string `json:"id"`
			UserName string `json:"userName"`
			Human    any    `json:"human"`
		} `json:"result"`
	}
	_, err := z.doJSON(ctx, http.MethodPost, "/management/v1/users/_search", map[string]any{
		"queries": []map[string]any{
			{"typeQuery": map[string]any{"type": "TYPE_HUMAN"}},
		},
	}, &searchResp)
	if err != nil {
		return "", err
	}
	for _, u := range searchResp.Result {
		if strings.EqualFold(u.UserName, username) {
			return u.ID, nil
		}
	}
	if len(searchResp.Result) > 0 {
		return searchResp.Result[0].ID, nil
	}
	return "", errors.New("no human user found in ZITADEL")
}

func (z *zitadelClient) ensureHumanUser(ctx context.Context, username, firstName, lastName, password string) (string, error) {
	var searchResp struct {
		Result []struct {
			ID       string `json:"id"`
			UserName string `json:"userName"`
		} `json:"result"`
	}
	_, err := z.doJSON(ctx, http.MethodPost, "/management/v1/users/_search", map[string]any{
		"queries": []map[string]any{
			{"userNameQuery": map[string]any{"userName": username, "method": "TEXT_QUERY_METHOD_EQUALS"}},
		},
	}, &searchResp)
	if err != nil {
		return "", err
	}
	if len(searchResp.Result) > 0 {
		return searchResp.Result[0].ID, nil
	}

	var createResp struct {
		UserID string `json:"userId"`
	}
	_, err = z.doJSON(ctx, http.MethodPost, "/management/v1/users/human/_import", map[string]any{
		"userName": username,
		"profile": map[string]any{
			"firstName":         firstName,
			"lastName":          lastName,
			"displayName":       firstName + " " + lastName,
			"preferredLanguage": "en",
		},
		"email": map[string]any{
			"email":           username,
			"isEmailVerified": true,
		},
		"password":               password,
		"passwordChangeRequired": false,
	}, &createResp)
	if err != nil {
		return "", err
	}
	return createResp.UserID, nil
}

func (z *zitadelClient) ensureUserGrant(ctx context.Context, userID, projectID string, roles []string) error {
	status, err := z.doJSON(ctx, http.MethodPost, "/management/v1/users/"+userID+"/grants", map[string]any{
		"projectId": projectID,
		"roleKeys":  roles,
	}, nil)
	if err != nil && status != http.StatusConflict {
		return err
	}
	return nil
}

func bootstrapOpenFGA(ctx context.Context, addr, apiToken, coordinatorUserID, participantUserID string) (string, string, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return "", "", fmt.Errorf("dial openfga: %w", err)
	}
	defer func() { _ = conn.Close() }()

	client := openfgav1.NewOpenFGAServiceClient(conn)
	rpcCtx := ctx
	if apiToken != "" {
		rpcCtx = metadata.AppendToOutgoingContext(rpcCtx, "authorization", "Bearer "+apiToken)
	}

	var storeID string
	for attempt := range 20 {
		storesResp, err := client.ListStores(rpcCtx, &openfgav1.ListStoresRequest{})
		if err == nil {
			for _, s := range storesResp.GetStores() {
				if s.GetName() == defaultProjectName {
					storeID = s.GetId()
					break
				}
			}
			break
		}
		if attempt == 19 {
			return "", "", fmt.Errorf("openfga not ready: %w", err)
		}
		time.Sleep(1 * time.Second)
	}

	if storeID == "" {
		created, err := client.CreateStore(rpcCtx, &openfgav1.CreateStoreRequest{Name: defaultProjectName})
		if err != nil {
			return "", "", fmt.Errorf("create store: %w", err)
		}
		storeID = created.GetId()
	}

	modelResp, err := client.WriteAuthorizationModel(rpcCtx, &openfgav1.WriteAuthorizationModelRequest{
		StoreId:         storeID,
		SchemaVersion:   "1.1",
		TypeDefinitions: complianceTypeDefinitions(),
		Conditions: map[string]*openfgav1.Condition{
			"non_expired_grant": {
				Name:       "non_expired_grant",
				Expression: "current_time < expires_at",
				Parameters: map[string]*openfgav1.ConditionParamTypeRef{
					"current_time": {TypeName: openfgav1.ConditionParamTypeRef_TYPE_NAME_TIMESTAMP},
					"expires_at":   {TypeName: openfgav1.ConditionParamTypeRef_TYPE_NAME_TIMESTAMP},
				},
			},
		},
	})
	if err != nil {
		return "", "", fmt.Errorf("write authorization model: %w", err)
	}

	tuples := []*openfgav1.TupleKey{
		{User: "user:" + coordinatorUserID, Relation: "admin", Object: "study:alpha"},
		{User: "study:alpha", Relation: "study", Object: "site:alpha/site-1"},
		{User: "study:alpha", Relation: "study", Object: "site:alpha/site-2"},
		{User: "study:alpha", Relation: "study", Object: "site:alpha/site-3"},
		{User: "user:" + participantUserID, Relation: "participant", Object: "study:alpha"},
		{User: "user:" + participantUserID, Relation: "owner", Object: "participant:alpha/" + defaultParticipantCode},
	}
	for _, tk := range tuples {
		_, err := client.Write(rpcCtx, &openfgav1.WriteRequest{
			StoreId:              storeID,
			AuthorizationModelId: modelResp.GetAuthorizationModelId(),
			Writes:               &openfgav1.WriteRequestWrites{TupleKeys: []*openfgav1.TupleKey{tk}},
		})
		if err != nil && !strings.Contains(err.Error(), "already exists") {
			return "", "", fmt.Errorf("write tuple (%s %s %s): %w", tk.GetUser(), tk.GetRelation(), tk.GetObject(), err)
		}
	}

	return storeID, modelResp.GetAuthorizationModelId(), nil
}

func complianceTypeDefinitions() []*openfgav1.TypeDefinition {
	directThis := &openfgav1.Userset{Userset: &openfgav1.Userset_This{This: &openfgav1.DirectUserset{}}}
	userRef := []*openfgav1.RelationReference{{Type: "user"}}
	userMonitorRef := []*openfgav1.RelationReference{{Type: "user", Condition: "non_expired_grant"}}

	return []*openfgav1.TypeDefinition{
		{Type: "user"},
		{
			Type: "study",
			Relations: map[string]*openfgav1.Userset{
				"admin":       directThis,
				"coordinator": directThis,
				"monitor":     directThis,
				"participant": directThis,
				"view": {
					Userset: &openfgav1.Userset_Union{
						Union: &openfgav1.Usersets{
							Child: []*openfgav1.Userset{
								{Userset: &openfgav1.Userset_ComputedUserset{ComputedUserset: &openfgav1.ObjectRelation{Relation: "admin"}}},
								{Userset: &openfgav1.Userset_ComputedUserset{ComputedUserset: &openfgav1.ObjectRelation{Relation: "coordinator"}}},
								{Userset: &openfgav1.Userset_ComputedUserset{ComputedUserset: &openfgav1.ObjectRelation{Relation: "monitor"}}},
								{Userset: &openfgav1.Userset_ComputedUserset{ComputedUserset: &openfgav1.ObjectRelation{Relation: "participant"}}},
							},
						},
					},
				},
			},
			Metadata: &openfgav1.Metadata{
				Relations: map[string]*openfgav1.RelationMetadata{
					"admin":       {DirectlyRelatedUserTypes: userRef},
					"coordinator": {DirectlyRelatedUserTypes: userRef},
					"monitor":     {DirectlyRelatedUserTypes: userMonitorRef},
					"participant": {DirectlyRelatedUserTypes: userRef},
					"view":        {},
				},
			},
		},
		{
			Type: "site",
			Relations: map[string]*openfgav1.Userset{
				"study":       directThis,
				"coordinator": directThis,
				"monitor":     directThis,
				"view": {
					Userset: &openfgav1.Userset_Union{
						Union: &openfgav1.Usersets{
							Child: []*openfgav1.Userset{
								{Userset: &openfgav1.Userset_ComputedUserset{ComputedUserset: &openfgav1.ObjectRelation{Relation: "coordinator"}}},
								{Userset: &openfgav1.Userset_ComputedUserset{ComputedUserset: &openfgav1.ObjectRelation{Relation: "monitor"}}},
								{Userset: &openfgav1.Userset_TupleToUserset{
									TupleToUserset: &openfgav1.TupleToUserset{
										Tupleset:        &openfgav1.ObjectRelation{Relation: "study"},
										ComputedUserset: &openfgav1.ObjectRelation{Relation: "admin"},
									},
								}},
							},
						},
					},
				},
			},
			Metadata: &openfgav1.Metadata{
				Relations: map[string]*openfgav1.RelationMetadata{
					"study":       {DirectlyRelatedUserTypes: []*openfgav1.RelationReference{{Type: "study"}}},
					"coordinator": {DirectlyRelatedUserTypes: userRef},
					"monitor":     {DirectlyRelatedUserTypes: userMonitorRef},
					"view":        {},
				},
			},
		},
		{
			Type: "participant",
			Relations: map[string]*openfgav1.Userset{
				"site":  directThis,
				"owner": directThis,
				"view": {
					Userset: &openfgav1.Userset_Union{
						Union: &openfgav1.Usersets{
							Child: []*openfgav1.Userset{
								{Userset: &openfgav1.Userset_ComputedUserset{ComputedUserset: &openfgav1.ObjectRelation{Relation: "owner"}}},
								{Userset: &openfgav1.Userset_TupleToUserset{
									TupleToUserset: &openfgav1.TupleToUserset{
										Tupleset:        &openfgav1.ObjectRelation{Relation: "site"},
										ComputedUserset: &openfgav1.ObjectRelation{Relation: "view"},
									},
								}},
							},
						},
					},
				},
			},
			Metadata: &openfgav1.Metadata{
				Relations: map[string]*openfgav1.RelationMetadata{
					"site":  {DirectlyRelatedUserTypes: []*openfgav1.RelationReference{{Type: "site"}}},
					"owner": {DirectlyRelatedUserTypes: userRef},
					"view":  {},
				},
			},
		},
	}
}
