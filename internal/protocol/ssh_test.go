package protocol

import "testing"

func TestSSHRoundTrip(t *testing.T) {
	n, name, err := parseSSH("ssh://alice:secret@example.com:2222", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "ssh" || n.Username != "alice" || n.Password != "secret" || n.Port != 2222 || name != "" {
		t.Fatalf("parsed = %+v name=%q", n, name)
	}
	link, err := renderSSH(n)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := parseSSH(link, "")
	if err != nil {
		t.Fatal(err)
	}
	if back.Username != "alice" || back.Password != "secret" || back.Server != "example.com" {
		t.Fatalf("round trip = %+v", back)
	}
}

func TestSSHClashRoundTrip(t *testing.T) {
	n := &Node{Protocol: "ssh", Server: "example.com", Port: 22, Username: "bob", Password: "pw", Extra: map[string]string{"ssh-private-key": "KEY"}}
	m := map[string]any{"name": "x", "server": n.Server, "port": n.Port}
	if err := renderClashSSH(m, n); err != nil {
		t.Fatal(err)
	}
	back := &Node{Extra: map[string]string{}}
	if err := parseClashSSH(back, m); err != nil {
		t.Fatal(err)
	}
	if back.Username != "bob" || back.Password != "pw" || back.Extra["ssh-private-key"] != "KEY" {
		t.Fatalf("clash round trip = %+v", back)
	}
}
