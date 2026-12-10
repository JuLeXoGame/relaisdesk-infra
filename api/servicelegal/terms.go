// Package servicelegal fixes the separately accepted optional-service contract.
package servicelegal

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"strings"
)

const Version = "2026-09-24-prestations-v2"
const URL = "/prestations/conditions-2026-09-19.html"

//go:embed conditions-2026-09-19.txt
var rawDocument string

// Document is the accepted text, always with LF line endings. A Windows
// checkout can turn the embedded file into CRLF, which changed Hash() and made
// every stored acceptance (and the website's pinned digest) stop matching.
var Document = strings.ReplaceAll(rawDocument, "\r\n", "\n")

// PinnedHash is the SHA-256 of the accepted v2 text, as stored with existing
// acceptances and pinned in the client area.
const PinnedHash = "26ba39877c9d6a90189c1e3054eebb9ba901626fe11f412b102efb62b121a3f8"

func Hash() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(Document))) }
