package service

import "testing"

// Every key spends its own heavy calls: not the browser's, not the local token's agents', not another key's
// (SDD-007 section 3.11 item 9).
func TestEveryKeyHasItsOwnHeavyBucket(t *testing.T) {
	t.Parallel()

	buckets := map[string]string{
		"key a":       heavyBucket(Caller{Actor: "key:key_0000000001"}),
		"key b":       heavyBucket(Caller{Actor: "key:key_0000000002"}),
		"the browser": heavyBucket(Caller{Actor: "local:ui", Browser: true}),
		"the token":   heavyBucket(Caller{Actor: "local:claude-code"}),
		"the CLI":     heavyBucket(Caller{Actor: "local:cli"}),
	}

	seen := map[string]string{}

	for name, bucket := range buckets {
		if other, dup := seen[bucket]; dup && name != "the token" && name != "the CLI" {
			t.Errorf("%s and %s share the bucket %q", name, other, bucket)
		}

		seen[bucket] = name
	}

	if buckets["the token"] != buckets["the CLI"] {
		t.Errorf(
			"the agents of the token no longer share a bucket: %q and %q",
			buckets["the token"],
			buckets["the CLI"],
		)
	}
}

// The owner of the keys of the installation is no user id, and the scopes of a key of local mode are the four.
func TestTheOwnerOfTheKeysOfTheInstallationIsNoUserID(t *testing.T) {
	t.Parallel()

	if got := InstallationKeyOwner; got == "" || got[:4] == "usr_" {
		t.Errorf("the owner of the keys of the installation looks like a user id: %q", got)
	}

	for _, scope := range installationScopes {
		if scope == ScopeAdmin || scope == ScopePostsRead {
			t.Errorf("a key of local mode may hold %s", scope)
		}
	}
}
