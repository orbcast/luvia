package videocache

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
)

// TestAReaderGetsAllOfAnObjectAsItEnds covers the moment an object is finished:
// a reader looking just then must not take it for ended before its last bytes
// are told of.
func TestAReaderGetsAllOfAnObjectAsItEnds(t *testing.T) {
	routes := map[string][]byte{}
	for i := range 400 {
		routes[fmt.Sprintf("/%d.ts", i)] = []byte(strings.Repeat("x", 300))
	}
	server, _ := newMediaServer(t, routes)
	// Little room: making some for an object draws the moment out.
	cache := newCache(t, t.TempDir(), Options{Client: server.Client(), MaxBytes: 3000})
	var readers sync.WaitGroup
	for lane := range 4 {
		readers.Go(func() {
			for i := lane; i < 400; i += 4 {
				response, err := server.Client().Get(cache.ProxyURL(fmt.Sprintf("%s/%d.ts", server.URL, i)))
				if err != nil {
					t.Error(err)
					return
				}
				body, err := io.ReadAll(response.Body)
				if err != nil || len(body) != 300 {
					t.Errorf("object %d: %d bytes, %v", i, len(body), err)
				}
				response.Body.Close()
			}
		})
	}
	readers.Wait()
}
