package lxbox

import (
	"fmt"
	"os"
	"os/exec"
)

type Controller struct {
	Binary string
	cmd    *exec.Cmd
}

func New(binary string) *Controller { return &Controller{Binary: binary} }
func (c *Controller) Start() error {
	if c.Binary == "" {
		return fmt.Errorf("lxbox binary is not configured")
	}
	if _, err := os.Stat(c.Binary); err != nil {
		return err
	}
	c.cmd = exec.Command(c.Binary)
	return c.cmd.Start()
}
func (c *Controller) Stop() error {
	if c.cmd != nil && c.cmd.Process != nil {
		return c.cmd.Process.Kill()
	}
	return nil
}
