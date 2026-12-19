package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

const AgentVersion = "0.6.0"

type State struct {
	AgentID              string `json:"agent_id"`
	OrgID                string `json:"org_id"`
	ServerURL            string `json:"server_url,omitempty"`
	AgentWSURL           string `json:"agent_ws_url"`
	ScriptSignPubKeyHex  string `json:"script_sign_pub_key_hex"`
	RustDeskHost         string `json:"rustdesk_host,omitempty"`
	RustDeskRelay        string `json:"rustdesk_relay,omitempty"`
	RustDeskKey          string `json:"rustdesk_key,omitempty"`
	RustDeskConfig       string `json:"rustdesk_config,omitempty"`
	RustDeskInstallerURL string `json:"rustdesk_installer_url,omitempty"`
	RustDeskDisabled     bool   `json:"rustdesk_disabled,omitempty"`
}

type Paths struct {
	Dir       string
	StateFile string
	CertFile  string
	KeyFile   string
	CAFile    string
	LogFile   string
}

func DefaultDir() string {
	if v := os.Getenv("RMM_AGENT_DIR"); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "RMMAgent")
	}
	if os.Geteuid() == 0 {
		return "/etc/rmm-agent"
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".rmm-agent")
}

func ResolvePaths(dir string) Paths {
	if dir == "" {
		dir = DefaultDir()
	}
	return Paths{
		Dir:       dir,
		StateFile: filepath.Join(dir, "state.json"),
		CertFile:  filepath.Join(dir, "agent.crt"),
		KeyFile:   filepath.Join(dir, "agent.key"),
		CAFile:    filepath.Join(dir, "ca.crt"),
		LogFile:   filepath.Join(dir, "agent.log"),
	}
}

func LoadState(p Paths) (*State, error) {
	b, err := os.ReadFile(p.StateFile)
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func SaveState(p Paths, st *State, certPEM, keyPEM, caPEM []byte) error {
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(p.CertFile, certPEM, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(p.KeyFile, keyPEM, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(p.CAFile, caPEM, 0o644); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p.StateFile, b, 0o600)
}
