package api

import (
	"time"
)

func unix(s int64) time.Time {
	if s <= 0 {
		return time.Time{}
	}
	return time.Unix(s, 0).UTC()
}

const day = 24 * time.Hour
