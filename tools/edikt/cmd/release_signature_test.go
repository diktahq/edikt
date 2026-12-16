package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnerSignedRelease(t *testing.T) {
	// A prior disposable RC3 rehearsal supplied this signed manifest. Only
	// public data is needed to exercise both pin orders and tamper controls.
	raw, err := os.ReadFile("testdata/owner-manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		Signer, Other, Manifest string
		Signature               []byte
	}
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	key, recovery := vector.Signer, vector.Other
	doc, sig := []byte(vector.Manifest), vector.Signature
	previous := releaseKeyDER
	defer func() { releaseKeyDER = previous }()
	releaseKeyDER = key
	if ownerSigned("v0.9.1") || !ownerSigned("v1.0.0-rc1") || !ownerSigned("1.0.0") {
		t.Fatal("wrong signature route")
	}
	const name = "edikt-payload-v1.0.0-rc3.tar.gz"
	const observed = "c07676cc0bc0f972e16685bf86a56643739e00fc69875b7f85cafdafe9d057e8"
	if err := verifyOwnerManifest(key, doc, sig, name, observed); err != nil {
		t.Fatal(err)
	}
	for _, pins := range []string{key + ":" + recovery, recovery + ":" + key} {
		if err := verifyOwnerManifest(pins, doc, sig, name, observed); err != nil {
			t.Fatal(err)
		}
	}
	for label, err := range map[string]error{
		"unknown signer": verifyOwnerManifest(recovery, doc, sig, name, observed),
		"duplicate":      verifyOwnerManifest(key+":"+key, doc, sig, name, observed),
		"trailing empty": verifyOwnerManifest(key+":", doc, sig, name, observed),
		"bad second":     verifyOwnerManifest(key+":!", doc, sig, name, observed),
		"third pin":      verifyOwnerManifest(key+":"+key+":"+key, doc, sig, name, observed),
		"missing key":    verifyOwnerManifest("", doc, sig, name, observed),
		"bad manifest":   verifyOwnerManifest(key, append(doc, 10), sig, name, observed),
		"bad signature":  verifyOwnerManifest(key, doc, sig[1:], name, observed),
		"wrong tag":      verifyOwnerManifest(key, doc, sig, "other.tar.gz", observed),
		"bad archive":    verifyOwnerManifest(key, doc, sig, name, "wrong"),
	} {
		if err == nil {
			t.Errorf("%s accepted", label)
		}
	}
}

type offlineReleaseAssets map[string][]byte

func (assets offlineReleaseAssets) RoundTrip(req *http.Request) (*http.Response, error) {
	base := "https://github.com/diktahq/edikt/releases/download/v" + os.Getenv("EDIKT_TEST_OWNER_VERSION") + "/"
	path := strings.TrimPrefix(req.URL.String(), base)
	data, ok := assets[path]
	if !ok || path == req.URL.String() {
		return nil, fmt.Errorf("unexpected or absent asset %s", path)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data)), Header: make(http.Header)}, nil
}

// Exercise the launcher's download path with the bytes signed by OpenSSL
// in test/release/owner-signing.sh. No DNS, sockets, or live GitHub release.
func TestSignedPayloadOffline(t *testing.T) {
	dir := os.Getenv("EDIKT_TEST_OWNER_ASSETS")
	if dir == "" {
		t.Skip("run test/release/owner-signing.sh with the stamped candidate")
	}
	version := os.Getenv("EDIKT_TEST_OWNER_VERSION")
	payload := "edikt-payload-v" + version + ".tar.gz"
	const signature = "SHA256SUMS.rsa-sha256"
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	assets := offlineReleaseAssets{payload: read(payload), "SHA256SUMS": read("SHA256SUMS"), signature: read(signature)}
	before, transport := releaseKeyDER, http.DefaultTransport
	defer func() { releaseKeyDER = before; http.DefaultTransport = transport }()
	http.DefaultTransport = assets
	releaseKeyDER = os.Getenv("EDIKT_TEST_OWNER_PUBLIC")
	if releaseKeyDER == "" {
		t.Fatal("missing test key")
	}
	t.Setenv("EDIKT_INSTALL_REPO", "")
	t.Setenv("EDIKT_INSTALL_INSECURE", "1")
	root := t.TempDir()
	if err := downloadAndInstall(root, "v"+version, version); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "versions", version, "VERSION")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{payload, signature, "SHA256SUMS"} {
		saved := assets[name]
		assets[name] = append(bytes.Clone(saved), 0)
		root = t.TempDir()
		if err := downloadAndInstall(root, "v"+version, version); err == nil || !strings.Contains(err.Error(), "owner-signed release verification failed") {
			t.Errorf("modified %s: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(root, "versions", version)); !os.IsNotExist(err) {
			t.Error("installed unverified payload")
		}
		assets[name] = saved
	}
}
