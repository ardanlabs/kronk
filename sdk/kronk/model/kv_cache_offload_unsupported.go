//go:build !linux && !darwin

package model

import "errors"

func (cfg Config) prepareKVCacheOffload(required int64) (*byte, error) {
	return nil, errors.New("requires Linux or macOS")
}
