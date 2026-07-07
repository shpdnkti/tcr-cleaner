package version

import (
	"fmt"
	"io"
)

type Info struct {
	Version   string
	Commit    string
	BuildTime string
}

func Write(w io.Writer, info Info) error {
	_, err := fmt.Fprintf(w, "version: %s\ncommit: %s\nbuild_time: %s\n", info.Version, info.Commit, info.BuildTime)
	return err
}
