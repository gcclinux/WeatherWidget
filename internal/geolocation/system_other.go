//go:build !linux && !windows

package geolocation

import (
	"context"
	"fmt"
)

func systemLocation(context.Context) (coordinates, error) {
	return coordinates{}, fmt.Errorf("system location not supported")
}
