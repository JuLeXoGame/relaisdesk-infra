package servicelegal

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestPublishedServiceTermsMatchAcceptedDocument(t *testing.T) {
	b, err := os.ReadFile("../../relaisdesk/prestations/conditions-2026-09-19.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), []byte(Document)) {
		t.Fatal("published copy differs from accepted document")
	}
	js, err := os.ReadFile("../../relaisdesk/client/services.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), Hash()) || !strings.Contains(string(js), Version) {
		t.Fatal("portal must pin the terms version and digest")
	}
}

// The digest must not depend on how the file was checked out (CRLF on Windows).
func TestServiceTermsHashIsStable(t *testing.T) {
	if strings.Contains(Document, "\r") {
		t.Fatal("accepted document must use LF line endings")
	}
	if Hash() != PinnedHash {
		t.Fatalf("terms digest changed: %s (pinned %s)", Hash(), PinnedHash)
	}
}
