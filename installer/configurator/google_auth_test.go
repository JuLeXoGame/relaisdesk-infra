package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestLoginTechnicianGoogleDispatch(t *testing.T) {
	var receivedBody map[string]string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/technician/login/google" {
			_ = json.NewDecoder(r.Body).Decode(&receivedBody)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(TechnicianLoginResponse{
				Valid:     true,
				Token:     "google-tech-token-123",
				LicenseID: "MP-GOOGLE-001",
				Email:     "tech@gmail.com",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	origAPI := APIURL
	APIURL = ts.URL
	defer func() { APIURL = origAPI }()

	resp, err := loginTechnicianGoogle("my-google-credential-token", "MP-GOOGLE-001", "device-token-xyz")
	if err != nil {
		t.Fatalf("loginTechnicianGoogle failed: %v", err)
	}
	if !resp.Valid || resp.Token != "google-tech-token-123" || resp.LicenseID != "MP-GOOGLE-001" {
		t.Fatalf("Unexpected login response: %+v", resp)
	}
	if receivedBody["credential"] != "my-google-credential-token" ||
		receivedBody["license_id"] != "MP-GOOGLE-001" ||
		receivedBody["device_token"] != "device-token-xyz" {
		t.Fatalf("Unexpected request received by API: %+v", receivedBody)
	}
}

func TestGoogleOAuthLoopbackCallback(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	authURL, resChan, cleanup, err := startGoogleOAuthLoopback(ctx)
	if err != nil {
		t.Fatalf("startGoogleOAuthLoopback failed: %v", err)
	}
	defer cleanup()

	// Parse authURL to extract port and state
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("Failed to parse authURL %s: %v", authURL, err)
	}
	port := u.Query().Get("port")
	state := u.Query().Get("state")
	if port == "" || state == "" {
		t.Fatalf("authURL missing port or state: %s", authURL)
	}

	// 0. GET must be rejected (405) to avoid credential leakage in URLs/logs/Referer
	getResp, err := http.Get("http://127.0.0.1:" + port + "/callback?credential=test&state=" + state)
	if err != nil {
		t.Fatalf("GET callback failed: %v", err)
	}
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("Expected 405 on GET callback, got %d", getResp.StatusCode)
	}

	callbackURL := "http://127.0.0.1:" + port + "/callback"

	// 1. Send POST with invalid state -> should return 403
	invalidForm := url.Values{"credential": {"test"}, "state": {"wrongstate"}}.Encode()
	reqInvalid, err := http.NewRequest(http.MethodPost, callbackURL, strings.NewReader(invalidForm))
	if err != nil {
		t.Fatalf("build invalid POST failed: %v", err)
	}
	reqInvalid.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqInvalid.Header.Set("Origin", "https://relaisdesk.fr")
	respInvalid, err := http.DefaultClient.Do(reqInvalid)
	if err != nil {
		t.Fatalf("POST invalid state failed: %v", err)
	}
	respInvalid.Body.Close()
	if respInvalid.StatusCode != http.StatusForbidden {
		t.Fatalf("Expected 403 on invalid state, got %d", respInvalid.StatusCode)
	}

	// 2. Send POST with valid state and credential -> should return 200 and deliver to resChan
	validForm := url.Values{"credential": {"google-cred-token-456"}, "state": {state}}.Encode()
	reqValid, err := http.NewRequest(http.MethodPost, callbackURL, strings.NewReader(validForm))
	if err != nil {
		t.Fatalf("build valid POST failed: %v", err)
	}
	reqValid.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqValid.Header.Set("Origin", "https://relaisdesk.fr")
	respValid, err := http.DefaultClient.Do(reqValid)
	if err != nil {
		t.Fatalf("POST valid callback failed: %v", err)
	}
	respValid.Body.Close()
	if respValid.StatusCode != http.StatusOK {
		t.Fatalf("Expected 200 on valid callback, got %d", respValid.StatusCode)
	}

	select {
	case res := <-resChan:
		if res.Error != nil {
			t.Fatalf("resChan returned error: %v", res.Error)
		}
		if res.Credential != "google-cred-token-456" {
			t.Fatalf("Expected credential 'google-cred-token-456', got '%s'", res.Credential)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Timed out waiting for result on resChan")
	}
}
