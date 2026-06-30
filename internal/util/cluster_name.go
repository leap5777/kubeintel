package util

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
)

// NameExistsFunc is satisfied by db.ClusterRepo.NameExists.
type NameExistsFunc func(ctx context.Context, name string) (bool, error)

// GenerateClusterName builds a unique cluster name in the form
// "{provider}-{region}-{salt}" and keeps retrying with a fresh salt
// until the name is not already present in the DB.
//
// Example: "aws-ap-south-1-3f9a2c"
func GenerateClusterName(ctx context.Context, provider, region string, exists NameExistsFunc) (string, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	region = strings.ToLower(strings.TrimSpace(region))
	if provider == "" {
		provider = "cluster"
	}
	if region == "" {
		region = "unknown"
	}

	for range 10 {
		salt, err := randomHex(3) // 3 bytes → 6 hex chars
		if err != nil {
			return "", fmt.Errorf("generate cluster name: %w", err)
		}
		name := provider + "-" + region + "-" + salt
		taken, err := exists(ctx, name)
		if err != nil {
			return "", fmt.Errorf("generate cluster name: db check: %w", err)
		}
		if !taken {
			return name, nil
		}
	}
	return "", fmt.Errorf("generate cluster name: could not find unique name after 10 attempts")
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
