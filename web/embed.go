package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"sync"
)

//go:embed static/*
var StaticFS embed.FS

var (
	assetHashMu    sync.RWMutex
	assetHashCache = map[string]string{}
)

// AssetURL returns a cache-busted /static/<name>?v=<hash> URL derived from the
// embedded file's content hash so CDN and browser caches invalidate on deploys.
func AssetURL(name string) string {
	assetHashMu.RLock()
	if u, ok := assetHashCache[name]; ok {
		assetHashMu.RUnlock()
		return u
	}
	assetHashMu.RUnlock()

	data, err := StaticFS.ReadFile("static/" + name)
	url := "/static/" + name
	if err == nil {
		sum := sha256.Sum256(data)
		url += "?v=" + hex.EncodeToString(sum[:5])
	}

	assetHashMu.Lock()
	assetHashCache[name] = url
	assetHashMu.Unlock()
	return url
}
