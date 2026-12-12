//go:build !darwin && !linux

package archiveexporter

import "errors"

func availableBytes(_ string) (uint64, error) {
	return 0, errors.ErrUnsupported
}
