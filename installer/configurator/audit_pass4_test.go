package main

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestE6_GoogleOAuthLoopbackRequiresPOSTAndOrigin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	authURL, resCh, cleanup, err := startGoogleOAuthLoopback(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	port := q.Get("port")
	state := q.Get("state")
	if q.Get("proto") != "post" || port == "" || state == "" {
		t.Fatalf("unexpected authURL: %s", authURL)
	}
	callbackURL := "http://127.0.0.1:" + port + "/callback"

	// 1. GET with credential in query MUST be rejected (405).
	resp, err := http.Get(callbackURL + "?state=" + state + "&credential=leaked-jwt")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("E6: GET callback = %d, want 405", resp.StatusCode)
	}

	// 2. POST from untrusted Origin MUST be rejected (403).
	form := url.Values{"state": {state}, "credential": {"jwt-evil"}}
	reqEvil, _ := http.NewRequest(http.MethodPost, callbackURL, strings.NewReader(form.Encode()))
	reqEvil.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqEvil.Header.Set("Origin", "https://evil.example")
	respEvil, err := http.DefaultClient.Do(reqEvil)
	if err != nil {
		t.Fatal(err)
	}
	respEvil.Body.Close()
	if respEvil.StatusCode != http.StatusForbidden {
		t.Fatalf("E6: untrusted Origin = %d, want 403", respEvil.StatusCode)
	}

	// 3. POST from https://relaisdesk.fr with valid state MUST succeed and set Cache-Control: no-store.
	formOK := url.Values{"state": {state}, "credential": {"jwt-good-123"}}
	reqOK, _ := http.NewRequest(http.MethodPost, callbackURL, strings.NewReader(formOK.Encode()))
	reqOK.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqOK.Header.Set("Origin", "https://relaisdesk.fr")
	respOK, err := http.DefaultClient.Do(reqOK)
	if err != nil {
		t.Fatal(err)
	}
	respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK || respOK.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("E6: valid POST = %d Cache-Control=%q", respOK.StatusCode, respOK.Header.Get("Cache-Control"))
	}
	select {
	case res := <-resCh:
		if res.Error != nil || res.Credential != "jwt-good-123" {
			t.Fatalf("E6: unexpected result: %+v", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("E6: timed out waiting for credential")
	}
}

func TestE7_M3_M4_E10_M15_SecurityHelpers(t *testing.T) {
	// E7: Target ID validation & password file helper
	if id, err := validateConnectTargetID(" 123 456 789 "); err != nil || id != "123456789" {
		t.Fatalf("valid id rejected: %q %v", id, err)
	}
	for _, bad := range []string{"", "12345", "--password", "123456;calc", "abc123456"} {
		if _, err := validateConnectTargetID(bad); err == nil {
			t.Fatalf("E7: unsafe target id accepted: %q", bad)
		}
	}
	pwdPath, err := writeConnectPasswordFile("SuperSecret!2026")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(pwdPath)
	raw, err := os.ReadFile(pwdPath)
	if err != nil || string(raw) != "SuperSecret!2026" {
		t.Fatalf("E7: password file mismatch: %q %v", string(raw), err)
	}

	// M3: External browser URL allowlist
	for _, okURL := range []string{
		"https://relaisdesk.fr/client/",
		"https://api.relaisdesk.fr/docs",
		"https://checkout.stripe.com/c/pay/cs_test",
		"https://connect.stripe.com/setup/s/123",
	} {
		if _, err := validateExternalBrowserURL(okURL); err != nil {
			t.Fatalf("M3: valid URL rejected %q: %v", okURL, err)
		}
	}
	for _, badURL := range []string{
		"http://relaisdesk.fr/client/",
		"file:///C:/Windows/System32/calc.exe",
		"ms-msdt:/id",
		"https://evil.example/phish",
		"https://relaisdesk.fr.evil.example/",
		"https://user@relaisdesk.fr/",
	} {
		if _, err := validateExternalBrowserURL(badURL); err == nil {
			t.Fatalf("M3: dangerous URL accepted: %q", badURL)
		}
	}

	// M4: Windows setup waiter escapes % inside psQuoted
	bat := selfUpdateWindowsSetupWaiter(`C:\Users\%TEMP%\setup.exe`, `C:\Program Files\RelaisDesk\app.exe`, 1234, strings.Repeat("a", 64))
	if strings.Contains(bat, `%TEMP%`) && !strings.Contains(bat, `%%TEMP%%`) {
		t.Fatalf("M4: unescaped %%VAR%% in Windows waiter: %s", bat)
	}

	// E10: macOS update script extracts single tab-delimited absolute mount path
	macSh := selfUpdateMacScript("/tmp/test.dmg", strings.Repeat("b", 64))
	if !strings.Contains(macSh, `awk -F '\t' 'NF>=3 && $NF ~ /^\// {print $NF; exit}'`) {
		t.Fatalf("E10: macOS mount extraction script not fixed: %s", macSh)
	}

	// M15: clearCustomerSession clears device token and pending 2FA challenge
	customerSessionMu.Lock()
	customerSessionToken = "tok"
	customerDeviceToken = "dev"
	customerPendingChallenge = "chg"
	customerPendingEmail = "a@b.c"
	customerPendingEmailAllowed = true
	customerSessionMu.Unlock()
	clearCustomerSession()
	if getCustomerSessionToken() != "" || getCustomerDeviceToken() != "" {
		t.Fatal("M15: clearCustomerSession did not clear tokens")
	}
	if chg, eml, allowed := getCustomerPending(); chg != "" || eml != "" || allowed {
		t.Fatalf("M15: clearCustomerSession left pending 2FA: %q %q %v", chg, eml, allowed)
	}
}
