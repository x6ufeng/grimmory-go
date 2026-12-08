package ws

import (
	"fmt"
	"sync"
	"testing"
)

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

func TestHubConcurrentSubsAndSend(t *testing.T) {
	h := NewHub()
	c := &client{
		userID: 1,
		subs:   map[string]string{},
	}
	h.add(c)
	defer h.remove(c)

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(gid int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				id := fmt.Sprintf("sub-%d-%d", gid, i%5)
				c.subsMu.Lock()
				c.subs[id] = "/user/queue/book-add"
				c.subsMu.Unlock()

				h.sendFiltered("/user/queue/other", "application/json", []byte(`{}`), nil)

				c.subsMu.Lock()
				delete(c.subs, id)
				c.subsMu.Unlock()
			}
		}(g)
	}
	wg.Wait()
}
