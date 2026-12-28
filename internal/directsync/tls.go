package directsync

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"MyRreader/internal/fsutil"
	"MyRreader/internal/sync/secrets"
	"MyRreader/internal/sync/transport"
)

const (
	tlsKeySecretID   = "direct_tls_key"
	certFileName     = "server.crt"
	certValidityYrs  = 10
)

// TLSIdentity holds the server's self-signed ECDSA P-256 certificate, DPAPI-backed key,
// SHA-256 DER fingerprint, and human-verifiable 4-group SAS code.
type TLSIdentity struct {
	CertPEM     []byte
	KeyPEM      []byte
	Certificate tls.Certificate
	Fingerprint string
	SAS         string
}

type storedTLSKey struct {
	KeyPEM string `json:"keyPem"`
}

// ComputeCertFingerprint returns the lowercase hex SHA-256 digest of a DER-encoded X.509 certificate.
func ComputeCertFingerprint(certDER []byte) string {
	sum := sha256.Sum256(certDER)
	return hex.EncodeToString(sum[:])
}

// FormatSAS converts a SHA-256 hex certificate fingerprint into 4 uppercase 4-char groups (e.g. A1B2-C3D4-E5F6-0718)
// for manual TOFU verification between PC and Android.
func FormatSAS(certFp string) string {
	clean := strings.ToUpper(strings.TrimSpace(strings.ReplaceAll(certFp, ":", "")))
	if len(clean) < 16 {
		return clean
	}
	return fmt.Sprintf("%s-%s-%s-%s", clean[0:4], clean[4:8], clean[8:12], clean[12:16])
}

// LoadOrCreateIdentity loads an existing ECDSA P-256 certificate from directSyncDir and its private key
// from secrets.Store (DPAPI-protected), or generates a fresh 10-year identity if missing or unreadable.
func LoadOrCreateIdentity(directSyncDir string, store *secrets.Store, sanIPs []net.IP) (*TLSIdentity, error) {
	if strings.TrimSpace(directSyncDir) == "" {
		return nil, fmt.Errorf("directsync: empty identity dir")
	}
	if store == nil {
		return nil, fmt.Errorf("directsync: nil secrets store")
	}
	if err := os.MkdirAll(directSyncDir, 0o755); err != nil {
		return nil, fmt.Errorf("directsync: create dir: %w", err)
	}

	certPath := filepath.Join(directSyncDir, certFileName)
	if id, ok := tryLoadIdentity(certPath, store); ok {
		return id, nil
	}

	return generateAndPersistIdentity(certPath, store, sanIPs)
}

func tryLoadIdentity(certPath string, store *secrets.Store) (*TLSIdentity, bool) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, false
	}
	var keyRec storedTLSKey
	ok, err := store.Get(tlsKeySecretID, &keyRec)
	if err != nil {
		if errors.Is(err, transport.ErrUnauthorized) {
			return nil, false
		}
		return nil, false
	}
	if !ok || strings.TrimSpace(keyRec.KeyPEM) == "" {
		return nil, false
	}
	keyPEM := []byte(keyRec.KeyPEM)
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil || len(pair.Certificate) == 0 {
		return nil, false
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, false
	}
	if time.Now().After(leaf.NotAfter.Add(-24 * time.Hour)) {
		return nil, false
	}
	pair.Leaf = leaf
	fp := ComputeCertFingerprint(leaf.Raw)
	return &TLSIdentity{
		CertPEM:     certPEM,
		KeyPEM:      keyPEM,
		Certificate: pair,
		Fingerprint: fp,
		SAS:         FormatSAS(fp),
	}, true
}

func generateAndPersistIdentity(certPath string, store *secrets.Store, sanIPs []net.IP) (*TLSIdentity, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("directsync: generate ecdsa key: %w", err)
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, fmt.Errorf("directsync: serial: %w", err)
	}

	now := time.Now().UTC()
	ips := make([]net.IP, 0, len(sanIPs)+1)
	seenIP := map[string]bool{}
	addIP := func(ip net.IP) {
		if ip == nil {
			return
		}
		s := ip.String()
		if !seenIP[s] {
			seenIP[s] = true
			ips = append(ips, ip)
		}
	}
	addIP(net.ParseIP("127.0.0.1"))
	for _, ip := range sanIPs {
		addIP(ip)
	}

	tmpl := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName:   "Istochnik Sync Hub",
			Organization: []string{"Istochnik"},
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(certValidityYrs, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"istochnik-sync.local", "localhost"},
		IPAddresses:           ips,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, fmt.Errorf("directsync: create cert: %w", err)
	}

	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("directsync: marshal key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := fsutil.WriteFileAtomic(certPath, certPEM, 0o644); err != nil {
		return nil, fmt.Errorf("directsync: write cert: %w", err)
	}
	if err := store.Set(tlsKeySecretID, storedTLSKey{KeyPEM: string(keyPEM)}); err != nil {
		return nil, fmt.Errorf("directsync: store key in dpapi: %w", err)
	}

	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(derBytes)
	if err != nil {
		return nil, err
	}
	pair.Leaf = leaf
	fp := ComputeCertFingerprint(derBytes)

	return &TLSIdentity{
		CertPEM:     certPEM,
		KeyPEM:      keyPEM,
		Certificate: pair,
		Fingerprint: fp,
		SAS:         FormatSAS(fp),
	}, nil
}
