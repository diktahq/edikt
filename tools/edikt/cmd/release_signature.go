package cmd

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/release"
)

// Set only at link time for owner-signed releases. A download never supplies
// the colon-separated public keys. Unstamped builds and legacy releases keep the Sigstore verifier.
var releaseKeyDER string

func ownerSigned(tag string) bool {
	return releaseKeyDER != "" && !strings.HasPrefix(strings.TrimPrefix(tag, "v"), "0.")
}

func verifyOwnerManifest(key string, sums, signature []byte, payload, observed string) error {
	pins := strings.Split(key, ":")
	if len(pins) > 2 || (len(pins) == 2 && pins[0] == pins[1]) {
		return fmt.Errorf("invalid release key set")
	}
	digest := sha256.Sum256(sums)
	verified := false
	for _, pin := range pins {
		der, err := base64.StdEncoding.DecodeString(pin)
		if err != nil {
			return fmt.Errorf("invalid release key encoding: %w", err)
		}
		parsed, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return fmt.Errorf("invalid release key: %w", err)
		}
		pub, ok := parsed.(*rsa.PublicKey)
		if !ok || pub.N.BitLen() < 3072 {
			return fmt.Errorf("release verification requires an RSA public key of at least 3072 bits")
		}
		if rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], signature) == nil {
			verified = true
		}
	}
	if !verified {
		return fmt.Errorf("release signature rejected")
	}
	expected, listed := release.LookupSHA256SUMS(sums, payload)
	if !listed || !strings.EqualFold(expected, observed) {
		return fmt.Errorf("signed checksums missing or mismatched for %s", payload)
	}
	return nil
}

func verifyOwnerPayload(dir, tag, name, observed string) error {
	if installRepo() != defaultInstallRepo {
		return fmt.Errorf("owner-signed builds only trust %s releases", defaultInstallRepo)
	}
	fetch := func(asset string) ([]byte, error) {
		path := filepath.Join(dir, asset)
		if err := httpDownload(releaseBase()+"/"+tag+"/"+asset, path); err != nil {
			return nil, fmt.Errorf("fetching %s: %w", asset, err)
		}
		return os.ReadFile(path)
	}
	sums, err := fetch("SHA256SUMS")
	if err != nil {
		return err
	}
	signature, err := fetch("SHA256SUMS.rsa-sha256")
	if err != nil {
		return err
	}
	return verifyOwnerManifest(releaseKeyDER, sums, signature, name, observed)
}
