package runtime

import (
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/network"
)

func ParseContainerPort(raw string) (network.Port, error) {
	raw = strings.TrimSpace(raw)

	if raw == "" {
		raw = "80"
	}

	if !strings.Contains(raw, "/") {
		raw += "/tcp"
	}

	port, err := network.ParsePort(raw)
	var zeroPort network.Port
	if err != nil {
		return zeroPort, fmt.Errorf(
			"invalid container port %q: %w",
			raw,
			err,
		)
	}

	return port, nil
}
