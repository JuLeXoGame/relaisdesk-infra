package handlers_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"api/config"
	"api/handlers"
	"api/middleware"
	"api/networkauth"
	dbpkg "database"
)

func makeDeviceProof(t *testing.T, priv ed25519.PrivateKey, action, identifier, rustdeskID, hostname, osName, publicKey string) dbpkg.DeviceProof {
	t.Helper()
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	p := dbpkg.DeviceProof{
		Timestamp: time.Now().Unix(),
		Nonce:     base64.RawURLEncoding.EncodeToString(nonce[:]),
	}
	msg := dbpkg.DeviceProofMessage(action, identifier, rustdeskID, hostname, osName, publicKey, p)
	p.Signature = base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, msg))
	return p
}

func TestE1_CrossRouteBanAndAuthPendingDoesNotClearBan(t *testing.T) {
	db, err := dbpkg.InitDatabase(filepath.Join(t.TempDir(), "e1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	routeA := middleware.StrictAuthLimiter(2, time.Minute, db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	routeB := middleware.StrictAuthLimiter(2, time.Minute, db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	routePending := middleware.StrictAuthLimiter(2, time.Minute, db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		middleware.MarkAuthPending(r)
		w.WriteHeader(http.StatusOK)
	}))

	// 1 failure on route A, then a pending 2FA challenge (200 + MarkAuthPending) must NOT reset failure count.
	req1 := httptest.NewRequest(http.MethodPost, "/a", nil)
	req1.RemoteAddr = "198.51.100.10:1234"
	rec1 := httptest.NewRecorder()
	routeA.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusUnauthorized {
		t.Fatalf("req1 = %d", rec1.Code)
	}

	reqPending := httptest.NewRequest(http.MethodPost, "/pending", nil)
	reqPending.RemoteAddr = "198.51.100.10:1234"
	recPending := httptest.NewRecorder()
	routePending.ServeHTTP(recPending, reqPending)
	if recPending.Code != http.StatusOK {
		t.Fatalf("reqPending = %d", recPending.Code)
	}

	// Trigger DB ban with 5 failures (limit=5) while interleaving pending 2FA challenges on every attempt.
	routeC := middleware.StrictAuthLimiter(5, time.Minute, db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest(http.MethodPost, "/c", nil)
		r.RemoteAddr = "198.51.100.12:1234"
		routeC.ServeHTTP(httptest.NewRecorder(), r)
		rp := httptest.NewRequest(http.MethodPost, "/pending", nil)
		rp.RemoteAddr = "198.51.100.12:1234"
		routePending.ServeHTTP(httptest.NewRecorder(), rp)
	}
	// Route B (a separate StrictAuthLimiter instance) must immediately reject 198.51.100.12 with 429!
	reqB := httptest.NewRequest(http.MethodPost, "/b", nil)
	reqB.RemoteAddr = "198.51.100.12:1234"
	recB := httptest.NewRecorder()
	routeB.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusTooManyRequests {
		t.Fatalf("cross-route DB ban not enforced on routeB: got %d, want 429", recB.Code)
	}
}

func TestE3_DeviceRateLimitIsolatesByIP(t *testing.T) {
	handler := middleware.DeviceRateLimit(2, 100, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Valid") == "1" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))

	payload := []byte(`{"device_id":"DEV-VICTIM-0001"}`)
	// Attacker IP spams the victim's device_id until rate-limited.
	for i := 0; i < 4; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/devices/heartbeat", bytes.NewReader(payload))
		req.RemoteAddr = "203.0.113.50:4444"
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	// Legitimate device from its own IP must NOT be rate-limited.
	legitReq := httptest.NewRequest(http.MethodPost, "/api/v1/devices/heartbeat", bytes.NewReader(payload))
	legitReq.RemoteAddr = "198.51.100.99:5555"
	legitReq.Header.Set("X-Valid", "1")
	legitRec := httptest.NewRecorder()
	handler.ServeHTTP(legitRec, legitReq)
	if legitRec.Code != http.StatusOK {
		t.Fatalf("legitimate device heartbeat blocked by attacker IP: got %d, want 200", legitRec.Code)
	}
}

func TestM9_M11_AndMethodFallthrough(t *testing.T) {
	db, err := dbpkg.InitDatabase(filepath.Join(t.TempDir(), "devices-pass1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	lic, err := dbpkg.CreateLicense(db, "owner-m9@example.test", 365, 5, "Pro")
	if err != nil {
		t.Fatal(err)
	}
	var custID int64
	if err := db.QueryRow(`SELECT customer_id FROM licences WHERE license_id=?`, lic.LicenseID).Scan(&custID); err != nil {
		t.Fatal(err)
	}
	folderAllowed, err := dbpkg.CreateDeviceFolder(db, custID, lic.LicenseID, "Allowed", "")
	if err != nil {
		t.Fatal(err)
	}
	folderDenied, err := dbpkg.CreateDeviceFolder(db, custID, lic.LicenseID, "Denied", "")
	if err != nil {
		t.Fatal(err)
	}

	// Enroll two devices via park tokens into Allowed and Denied folders.
	_, tokA, err := dbpkg.CreateParkEnrollmentToken(db, custID, lic.LicenseID, "A", folderAllowed.FolderID, 5, 30)
	if err != nil {
		t.Fatal(err)
	}
	_, tokD, err := dbpkg.CreateParkEnrollmentToken(db, custID, lic.LicenseID, "D", folderDenied.FolderID, 5, 30)
	if err != nil {
		t.Fatal(err)
	}

	pubA, privA, _ := ed25519.GenerateKey(rand.Reader)
	pubAStr := base64.RawURLEncoding.EncodeToString(pubA)
	proofA := makeDeviceProof(t, privA, "enroll", dbpkg.NormalizePermanentCode(tokA), "71000001", "PC-A", "windows", pubAStr)
	devA, err := dbpkg.EnrollDeviceWithFullInfo(db, tokA, "71000001", "PC-A", "windows", pubAStr, "10.0.0.1", "AA:BB:CC:DD:EE:01", "", "1.0.0", proofA)
	if err != nil {
		t.Fatal(err)
	}
	pubD, privD, _ := ed25519.GenerateKey(rand.Reader)
	pubDStr := base64.RawURLEncoding.EncodeToString(pubD)
	proofD := makeDeviceProof(t, privD, "enroll", dbpkg.NormalizePermanentCode(tokD), "71000002", "PC-D", "windows", pubDStr)
	devD, err := dbpkg.EnrollDeviceWithFullInfo(db, tokD, "71000002", "PC-D", "windows", pubDStr, "10.0.0.2", "AA:BB:CC:DD:EE:02", "", "1.0.0", proofD)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE devices SET peer_auth_version=1 WHERE device_id IN (?,?)`, devA.DeviceID, devD.DeviceID); err != nil {
		t.Fatal(err)
	}

	// M9: Team member with access only to folderAllowed can POST /connect on devA, gets 403 on devD, gets 403 on DELETE devA.
	if err := dbpkg.SetCustomerPassword(db, "owner-m9@example.test", "OwnerPass2026!"); err != nil {
		t.Fatal(err)
	}
	ownerTok, _, _, err := dbpkg.ValidateCustomerPassword(db, "owner-m9@example.test", "OwnerPass2026!")
	if err != nil {
		t.Fatal(err)
	}
	inviteBody, _ := json.Marshal(map[string]any{
		"license_id": lic.LicenseID,
		"email":      "member-m9@example.test",
		"folder_ids": []string{folderAllowed.FolderID},
	})
	invReq := httptest.NewRequest(http.MethodPost, "/api/v1/customer/team/invitations", bytes.NewReader(inviteBody))
	invReq.Header.Set("Authorization", "Bearer "+ownerTok)
	invRec := httptest.NewRecorder()
	middleware.CustomerAuth(db)(handlers.CustomerTeamInviteHandler(db)).ServeHTTP(invRec, invReq)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("invite failed: %d %s", invRec.Code, invRec.Body.String())
	}
	members, err := dbpkg.ListOwnedTeamMembers(db, custID)
	if err != nil || len(members) != 1 {
		t.Fatalf("members = %+v err=%v", members, err)
	}
	invTok, _, err := dbpkg.IssueTeamInvitationToken(db, custID, members[0].MemberID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := dbpkg.AcceptTeamInvitation(db, invTok); err != nil {
		t.Fatal(err)
	}
	if err := dbpkg.SetCustomerPassword(db, "member-m9@example.test", "MemberPass2026!"); err != nil {
		t.Fatal(err)
	}
	authRes, _, err := dbpkg.ValidateTechnicianEmailPassword(db, "member-m9@example.test", "MemberPass2026!", "", lic.LicenseID)
	if err != nil || authRes.SessionToken == "" {
		t.Fatalf("team member login failed: %+v err=%v", authRes, err)
	}

	techAction := middleware.TechnicianAuth(db)(handlers.TechnicianDeviceActionHandler(db))

	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/technician/devices/"+devA.DeviceID+"/connect", nil)
	reqOK.Header.Set("Authorization", "Bearer "+authRes.SessionToken)
	recOK := httptest.NewRecorder()
	techAction.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("M9: team member connect on allowed device failed: %d %s", recOK.Code, recOK.Body.String())
	}

	reqDenied := httptest.NewRequest(http.MethodPost, "/api/v1/technician/devices/"+devD.DeviceID+"/connect", nil)
	reqDenied.Header.Set("Authorization", "Bearer "+authRes.SessionToken)
	recDenied := httptest.NewRecorder()
	techAction.ServeHTTP(recDenied, reqDenied)
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("M9: team member connect on denied device = %d, want 403", recDenied.Code)
	}

	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/technician/devices/"+devA.DeviceID, nil)
	reqDel.Header.Set("Authorization", "Bearer "+authRes.SessionToken)
	recDel := httptest.NewRecorder()
	techAction.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusForbidden {
		t.Fatalf("M9: team member DELETE device = %d, want 403", recDel.Code)
	}

	// Low: DELETE .../wake must return 405 and NOT delete the device.
	custAction := middleware.CustomerAuth(db)(handlers.CustomerDeviceActionHandler(db))
	reqBadMethod := httptest.NewRequest(http.MethodDelete, "/api/v1/customer/devices/"+devA.DeviceID+"/wake", nil)
	reqBadMethod.Header.Set("Authorization", "Bearer "+ownerTok)
	recBadMethod := httptest.NewRecorder()
	custAction.ServeHTTP(recBadMethod, reqBadMethod)
	if recBadMethod.Code != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /wake = %d, want 405", recBadMethod.Code)
	}
	if _, err := dbpkg.GetDeviceByID(db, devA.DeviceID); err != nil {
		t.Fatalf("DELETE /wake deleted the device! %v", err)
	}

	// M11: Queue an OTA update for devA, then heartbeat with missing release key -> pending update MUST remain pending!
	if err := dbpkg.QueueDeviceUpdate(db, devA.DeviceID, custID, "", "2.0.0"); err != nil {
		t.Fatal(err)
	}
	_, signPriv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := networkauth.NewSigner(signPriv, "test-k1", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	hbProof := makeDeviceProof(t, privA, "heartbeat", devA.DeviceID, "", "", "", pubAStr)
	hbBody, _ := json.Marshal(map[string]any{
		"device_id":   devA.DeviceID,
		"rustdesk_id": devA.RustDeskID,
		"timestamp":   hbProof.Timestamp,
		"nonce":       hbProof.Nonce,
		"signature":   hbProof.Signature,
	})
	hbReq := httptest.NewRequest(http.MethodPost, "/api/v1/devices/heartbeat", bytes.NewReader(hbBody))
	hbRec := httptest.NewRecorder()
	handlers.DeviceHeartbeatHandler(db, &config.Config{}, signer).ServeHTTP(hbRec, hbReq)
	if hbRec.Code != http.StatusOK {
		t.Fatalf("heartbeat failed: %d %s", hbRec.Code, hbRec.Body.String())
	}
	var status string
	if err := db.QueryRow(`SELECT status FROM device_update_requests WHERE device_id=? ORDER BY id DESC LIMIT 1`, devA.DeviceID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" {
		t.Fatalf("M11: OTA update was consumed even though manifest resolution failed (status=%q)", status)
	}
}
