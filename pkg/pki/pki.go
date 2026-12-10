package pki

import (
	"crypto/ecdsa"
	"crypto/ed25519"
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
	"strings"
	"time"
)

// Bundle holds the control plane's Root CA, Server TLS cert/key, and Ed25519 script signing keypair.
type Bundle struct {
	CACertPEM       []byte
	CAKeyPEM        []byte
	ServerCertPEM   []byte
	ServerKeyPEM    []byte
	ScriptPubKeyHex string
	ScriptPrivKey   ed25519.PrivateKey
	ScriptPubKey    ed25519.PublicKey

	caCert *x509.Certificate
	caKey  *ecdsa.PrivateKey
}

// GenerateBundle creates a fresh Root CA, Server TLS certificate (for given SAN hosts/IPs), and Ed25519 keypair.
func GenerateBundle(hosts []string) (*Bundle, error) {
	// 1. Root CA
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate CA key: %w", err)
	}
	caSerial, err := randomSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	caTmpl := &x509.Certificate{
		SerialNumber: caSerial,
		Subject: pkix.Name{
			CommonName:   "RMM Platform Root CA",
			Organization: []string{"RMM Platform"},
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            1,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, fmt.Errorf("create CA cert: %w", err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		return nil, err
	}
	caCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	caKeyDER, err := x509.MarshalECPrivateKey(caKey)
	if err != nil {
		return nil, err
	}
	caKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: caKeyDER})

	// 2. Server TLS certificate
	srvCertPEM, srvKeyPEM, err := issueServerCert(caCert, caKey, hosts)
	if err != nil {
		return nil, err
	}

	// 3. Ed25519 Script Signing Keypair
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ed25519 key: %w", err)
	}

	return &Bundle{
		CACertPEM:       caCertPEM,
		CAKeyPEM:        caKeyPEM,
		ServerCertPEM:   srvCertPEM,
		ServerKeyPEM:    srvKeyPEM,
		ScriptPubKeyHex: hex.EncodeToString(pub),
		ScriptPrivKey:   priv,
		ScriptPubKey:    pub,
		caCert:          caCert,
		caKey:           caKey,
	}, nil
}

// ParseBundle reconstructs a Bundle from persisted PEM/hex strings, regenerating Server TLS cert if hosts changed.
func ParseBundle(caCertPEM, caKeyPEM, srvCertPEM, srvKeyPEM []byte, scriptPrivHex string, hosts []string) (*Bundle, error) {
	caCert, err := parseCertPEM(caCertPEM)
	if err != nil {
		return nil, fmt.Errorf("parse CA cert: %w", err)
	}
	caKey, err := parseECKeyPEM(caKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("parse CA key: %w", err)
	}
	privBytes, err := hex.DecodeString(scriptPrivHex)
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid ed25519 private key hex")
	}
	priv := ed25519.PrivateKey(privBytes)
	pub := priv.Public().(ed25519.PublicKey)

	// Ensure server cert covers all current SANs; reissue from same CA if missing any host/IP.
	needReissue := len(srvCertPEM) == 0 || len(srvKeyPEM) == 0
	if !needReissue {
		srvCert, err := parseCertPEM(srvCertPEM)
		if err != nil || time.Until(srvCert.NotAfter) < 7*24*time.Hour {
			needReissue = true
		} else {
			for _, h := range hosts {
				if ip := net.ParseIP(h); ip != nil {
					if srvCert.VerifyHostname(ip.String()) != nil {
						needReissue = true
						break
					}
				} else if h != "" && srvCert.VerifyHostname(h) != nil {
					needReissue = true
					break
				}
			}
		}
	}
	if needReissue {
		srvCertPEM, srvKeyPEM, err = issueServerCert(caCert, caKey, hosts)
		if err != nil {
			return nil, err
		}
	}

	return &Bundle{
		CACertPEM:       caCertPEM,
		CAKeyPEM:        caKeyPEM,
		ServerCertPEM:   srvCertPEM,
		ServerKeyPEM:    srvKeyPEM,
		ScriptPubKeyHex: hex.EncodeToString(pub),
		ScriptPrivKey:   priv,
		ScriptPubKey:    pub,
		caCert:          caCert,
		caKey:           caKey,
	}, nil
}

func (b *Bundle) ScriptPrivKeyHex() string {
	return hex.EncodeToString(b.ScriptPrivKey)
}

func issueServerCert(caCert *x509.Certificate, caKey *ecdsa.PrivateKey, hosts []string) ([]byte, []byte, error) {
	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "rmm-control-plane",
			Organization: []string{"RMM Platform"},
		},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    now.AddDate(2, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:    []string{"localhost"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	seenDNS := map[string]bool{"localhost": true}
	seenIP := map[string]bool{"127.0.0.1": true, "::1": true}
	for _, h := range hosts {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if ip := net.ParseIP(h); ip != nil {
			if !seenIP[ip.String()] {
				tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
				seenIP[ip.String()] = true
			}
		} else if !seenDNS[h] {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
			seenDNS[h] = true
		}
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, &srvKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, fmt.Errorf("create server cert: %w", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(srvKey)
	if err != nil {
		return nil, nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

// SignAgentCSR validates an agent's CSR and signs a unique client certificate with CN=agentID and O=orgID.
func (b *Bundle) SignAgentCSR(csrPEM []byte, agentID, orgID string) (certPEM []byte, fingerprint string, err error) {
	block, _ := pem.Decode(csrPEM)
	if block == nil || block.Type != "CERTIFICATE REQUEST" {
		return nil, "", errors.New("invalid CSR PEM")
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, "", fmt.Errorf("parse CSR: %w", err)
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, "", fmt.Errorf("invalid CSR signature: %w", err)
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, "", err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   agentID,
			Organization: []string{orgID},
		},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    now.AddDate(2, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, b.caCert, csr.PublicKey, b.caKey)
	if err != nil {
		return nil, "", fmt.Errorf("sign agent cert: %w", err)
	}
	sum := sha256.Sum256(der)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), hex.EncodeToString(sum[:]), nil
}

// ServerTLSConfig returns a TLS 1.3 config verifying client certs when presented (strict mTLS enforced on /agent/ws).
func (b *Bundle) ServerTLSConfig() (*tls.Config, error) {
	srvCert, err := tls.X509KeyPair(b.ServerCertPEM, b.ServerKeyPEM)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(b.CACertPEM) {
		return nil, errors.New("failed to append CA cert to pool")
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{srvCert},
		ClientCAs:    pool,
		// VerifyClientCertIfGiven allows unauthenticated /api/v1/enroll on :8443 while
		// /agent/ws strictly checks len(r.TLS.VerifiedChains) > 0.
		ClientAuth: tls.VerifyClientCertIfGiven,
	}, nil
}

// GenerateAgentKeyAndCSR creates a fresh ECDSA P-256 private key and CSR on the endpoint.
func GenerateAgentKeyAndCSR(hostname string) (keyPEM, csrPEM []byte, err error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: hostname},
	}, priv)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	csrPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER})
	return keyPEM, csrPEM, nil
}

// CanonicalScriptPayload produces the deterministic byte sequence signed by Ed25519.
// Normalizes CRLF to LF so line-ending transport differences never break valid signatures.
func CanonicalScriptPayload(shell, body string) []byte {
	normBody := strings.ReplaceAll(body, "\r\n", "\n")
	return []byte("rmm-script-v1\n" + strings.ToLower(strings.TrimSpace(shell)) + "\n" + normBody)
}

// SignScript signs (shell, body) using the control plane's Ed25519 private key.
func SignScript(priv ed25519.PrivateKey, shell, body string) string {
	sig := ed25519.Sign(priv, CanonicalScriptPayload(shell, body))
	return hex.EncodeToString(sig)
}

// VerifyScript verifies an Ed25519 script signature using the pinned public key hex.
func VerifyScript(pubHex, shell, body, sigHex string) error {
	pubBytes, err := hex.DecodeString(strings.TrimSpace(pubHex))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid pinned ed25519 public key")
	}
	sigBytes, err := hex.DecodeString(strings.TrimSpace(sigHex))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("invalid script signature encoding")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), CanonicalScriptPayload(shell, body), sigBytes) {
		return errors.New("ed25519 script signature verification failed")
	}
	return nil
}

// CanonicalAgentReleasePayload produces the deterministic byte sequence signed by Ed25519 for agent A/B self-updates.
func CanonicalAgentReleasePayload(version, osName, arch, sha256Hex string) []byte {
	return []byte(
		"rmm-agent-release-v1\n" +
			strings.TrimSpace(version) + "\n" +
			strings.ToLower(strings.TrimSpace(osName)) + "\n" +
			strings.ToLower(strings.TrimSpace(arch)) + "\n" +
			strings.ToLower(strings.TrimSpace(sha256Hex)),
	)
}

// SignAgentRelease signs an agent binary release metadata tuple using the control plane's Ed25519 private key.
func SignAgentRelease(priv ed25519.PrivateKey, version, osName, arch, sha256Hex string) string {
	sig := ed25519.Sign(priv, CanonicalAgentReleasePayload(version, osName, arch, sha256Hex))
	return hex.EncodeToString(sig)
}

// VerifyAgentRelease verifies an Ed25519 agent release signature against the agent's pinned public key.
func VerifyAgentRelease(pubHex, version, osName, arch, sha256Hex, sigHex string) error {
	pubBytes, err := hex.DecodeString(strings.TrimSpace(pubHex))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid pinned ed25519 public key")
	}
	sigBytes, err := hex.DecodeString(strings.TrimSpace(sigHex))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("invalid agent release signature encoding")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), CanonicalAgentReleasePayload(version, osName, arch, sha256Hex), sigBytes) {
		return errors.New("ed25519 agent release signature verification failed")
	}
	return nil
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

func parseCertPEM(pemBytes []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("empty cert PEM")
	}
	return x509.ParseCertificate(block.Bytes)
}

func parseECKeyPEM(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("empty key PEM")
	}
	return x509.ParseECPrivateKey(block.Bytes)
}
