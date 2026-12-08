package windows

import (
	"os"
	"os/exec"
)

type Storage struct{}

func (Storage) Read(path string) ([]byte, error)     { return os.ReadFile(path) }
func (Storage) Write(path string, data []byte) error { return os.WriteFile(path, data, 0644) }

type ProcessManager struct{ commands map[string]*exec.Cmd }

func NewProcessManager() *ProcessManager {
	return &ProcessManager{commands: make(map[string]*exec.Cmd)}
}
func (p *ProcessManager) Start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	p.commands[name] = cmd
	return nil
}
func (p *ProcessManager) Stop(name string) error {
	if c := p.commands[name]; c != nil && c.Process != nil {
		return c.Process.Kill()
	}
	return nil
}
