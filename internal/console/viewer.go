package console

import (
	"fmt"

	"threadspire/internal/viewer"
)

func (c *Console) openViewer(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("viewer: takes no arguments")
	}
	if c.viewerURL == "" {
		url, stop, err := viewer.Start(c.events)
		if err != nil {
			return err
		}
		c.viewerURL, c.viewerStop = url, stop
	}
	_, err := fmt.Fprintf(c.out, "3D viewer: %s\n", c.viewerURL)
	return err
}

func (c *Console) closeViewer() {
	if c.viewerStop != nil {
		_ = c.viewerStop()
	}
}
