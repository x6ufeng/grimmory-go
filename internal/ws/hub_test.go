package ws

import "testing"

func TestParseFrame(t *testing.T) {
	raw := []byte("CONNECT\naccept-version:1.2\nhost:localhost\nAuthorization:Bearer abc\n\n\x00")
	frames := splitFrames(raw)
	if len(frames) != 1 {
		t.Fatalf("frames=%d", len(frames))
	}
	cmd, headers, _ := parseFrame(frames[0])
	if cmd != "CONNECT" {
		t.Fatalf("cmd=%q", cmd)
	}
	if headers["accept-version"] != "1.2" {
		t.Fatalf("%v", headers)
	}
	if headers["authorization"] != "Bearer abc" {
		t.Fatalf("auth=%q", headers["authorization"])
	}
}

func TestDestMatches(t *testing.T) {
	if !destMatches("/user/queue/task-progress", "/user/queue/task-progress") {
		t.Fatal("exact")
	}
}
