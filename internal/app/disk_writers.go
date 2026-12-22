package app

import (
	"log"

	"douyin/internal/atomicfile"
)

// diskWritesWait has saveInBackground return once data is written: in tests,
// where a write left running met the removal of the test's temp dir.
var diskWritesWait bool

// saveInBackground replaces file with data off the UI thread, so a slow
// disk, Defender's scan or a retried rename never hangs a click (#941);
// what names the file in the log should the write fail. UI thread only.
func (a *app) saveInBackground(file, what string, data []byte) {
	w := a.diskWriters[file]
	if w == nil {
		if a.diskWriters == nil {
			a.diskWriters = map[string]*atomicfile.Writer{}
		}
		w = atomicfile.NewWriter(file, 0o600, func(err error) {
			log.Printf("douyin: %s not kept: %v", what, err)
		})
		a.diskWriters[file] = w
	}
	w.Save(data)
	if diskWritesWait {
		w.Flush()
	}
}

// flushDiskWriters waits until what saveInBackground was given is written.
func (a *app) flushDiskWriters() {
	for _, w := range a.diskWriters {
		w.Flush()
	}
}
