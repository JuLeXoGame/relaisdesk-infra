// Package servicelegal fixes the separately accepted optional-service contract.
package servicelegal

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"strings"
)

const Version = "2026-12-11-prestations-v3"
const URL = "/prestations/conditions-2026-12-11.html"

//go:embed conditions-2026-12-11.txt
var rawDocument string

// Document is the accepted text, always with LF line endings. A Windows
// checkout can turn the embedded file into CRLF, which changed Hash() and made
// every stored acceptance (and the website's pinned digest) stop matching.
var Document = strings.ReplaceAll(rawDocument, "\r\n", "\n")

// PinnedHash is the SHA-256 of the current (v3) text, as stored with
// acceptances and pinned in the client area. v2 was 26ba3987…a3f8.
const PinnedHash = "84c094862f7f673468bf67f06b4a8707995efa4897ec41ffba3d480a372cf21a"

func Hash() string { return fmt.Sprintf("%x", sha256.Sum256([]byte(Document))) }
