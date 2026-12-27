//go:build deps

// Package deps keeps the chosen modules in go.mod until the lane that needs each one uses it. So go.mod
// is the same in all lanes, and joining them has no conflict there. Take a line out when its module is in
// use, and the folder when the list is empty.
package deps

import (
	_ "charm.land/bubbles/v2/table"
	_ "github.com/gosnmp/gosnmp"
)
