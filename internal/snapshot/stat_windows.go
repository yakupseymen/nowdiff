//go:build windows

package snapshot

import "os"

func fileID(info os.FileInfo) (inode, dev uint64) {
	return 0, 0
}
