package cli

import "os"

// ownedByCaller has nothing to compare on Windows, where a folder has no uid.
func ownedByCaller(string, os.FileInfo) error { return nil }
