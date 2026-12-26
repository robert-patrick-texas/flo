//go:build deps

// Package deps keeps the chosen modules in go.mod until the lane that needs each one uses it. So go.mod
// is the same in all lanes, and joining them has no conflict there. Take a line out when its module is in
// use, and the folder when the list is empty.
package deps

import (
	_ "charm.land/bubbles/v2/table"
	_ "charm.land/bubbletea/v2"
	_ "charm.land/lipgloss/v2"
	_ "github.com/gaissmai/bart"
	_ "github.com/gosnmp/gosnmp"
	_ "github.com/netsampler/goflow2/v2/decoders/netflow"
	_ "golang.org/x/crypto/argon2"
)
