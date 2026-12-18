package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// keysCmd makes a throwaway signing key: the load generator signs test tokens
// with it, and the verifier under test trusts its JWKS.
func keysCmd(args []string) error {
	fs := flag.NewFlagSet("keys", flag.ExitOnError)
	dir := fs.String("dir", "bench-keys", "where to write signing.seed and jwks.json")
	fs.Parse(args)
	k, err := agenttoken.NewKey()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*dir, "signing.seed"), []byte(hex.EncodeToString(k.Seed())+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(*dir, "jwks.json"), agenttoken.MarshalJWKS(k), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s/signing.seed and %s/jwks.json (key %s)\n", *dir, *dir, k.ID)
	return nil
}

func loadKey(dir string) (*agenttoken.Key, error) {
	data, err := os.ReadFile(filepath.Join(dir, "signing.seed"))
	if err != nil {
		return nil, fmt.Errorf("%w (make one with: katana-bench keys -dir %s)", err, dir)
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, err
	}
	return agenttoken.KeyFromSeed(seed)
}
