package visualization

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestChainIDForModule(t *testing.T) {
	cases := map[string]string{
		"recon/nmap": "01", "enumeration/ffuf": "02",
		"vulnerability-analysis/nuclei": "03", "web-app/nikto": "04",
		"exploitation/sqlmap": "05", "password-attacks/hashcat": "06",
		"privesc/pspy": "07", "active-directory/netexec": "08",
		"pivoting-lateral-movement/impacket-smbexec": "09",
		"reporting-templates/pandoc":                 "10", "shells/msfvenom": "11",
		"cmd-powershell/impacket-wmiexec": "12", "network-analysis/tcpdump": "13",
		"cryptography/openssl": "14", "social-engineering/gophish": "15",
	}
	for moduleID, want := range cases {
		if got, ok := ChainIDForModule(moduleID); !ok || got != want {
			t.Errorf("ChainIDForModule(%q) = %q, %v; want %q", moduleID, got, ok, want)
		}
	}
	for _, moduleID := range []string{"", "unrelated/tool", "recon/", "recon/nmap/scan"} {
		if _, ok := ChainIDForModule(moduleID); ok {
			t.Errorf("ChainIDForModule(%q) unexpectedly matched", moduleID)
		}
	}
}

func TestHubReplayAndActiveSnapshot(t *testing.T) {
	hub := NewHub()
	now := time.Now()
	start, ok := NewEvent("S000001", "recon/nmap", Started, "running", now)
	if !ok {
		t.Fatal("could not create start event")
	}
	hub.Publish(start)
	replay, ch, stop := hub.Subscribe(0, false)
	if len(replay) != 1 || replay[0].Type != Started || replay[0].ChainID != "01" {
		t.Fatalf("initial snapshot = %#v", replay)
	}
	complete, ok := NewEvent("S000001", "recon/nmap", Completed, "completed", now.Add(time.Second))
	if !ok {
		t.Fatal("could not create completion event")
	}
	hub.Publish(complete)
	select {
	case got := <-ch:
		if got.Type != Completed || got.Sequence <= replay[0].Sequence {
			t.Fatalf("stream event = %#v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("completion event did not reach subscriber")
	}
	stop()

	replay, _, stop = hub.Subscribe(replay[0].Sequence, true)
	defer stop()
	if len(replay) != 1 || replay[0].Type != Completed {
		t.Fatalf("reconnect replay = %#v", replay)
	}
}

func TestEventContractIsSanitized(t *testing.T) {
	event, ok := NewEvent("S000002", "social-engineering/gophish", Failed, "failed", time.Now())
	if !ok {
		t.Fatal("could not create event")
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, field := range []string{"runId", "moduleId", "chainId", "timestamp", "type", "metadata", "status"} {
		if !strings.Contains(text, `"`+field+`"`) {
			t.Errorf("event is missing %q: %s", field, text)
		}
	}
	for _, field := range []string{"summary", "output", "token", "password", "secret"} {
		if strings.Contains(strings.ToLower(text), field) {
			t.Errorf("event contains sensitive field %q: %s", field, text)
		}
	}
	if _, ok := NewEvent("S000002", "social-engineering/gophish", Completed, "failed", time.Now()); ok {
		t.Fatal("accepted mismatched terminal status")
	}
}
