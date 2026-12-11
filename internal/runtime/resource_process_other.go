//go:build !darwin && !linux && !windows

package runtime

import "errors"

func readResourceProcesses() (map[int]resourceProcess, error) {
	return nil, errors.New("process resource sampling is unsupported on this platform")
}
