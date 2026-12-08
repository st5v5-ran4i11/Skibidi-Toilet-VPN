package platform

type Storage interface {
	Read(path string) ([]byte, error)
	Write(path string, data []byte) error
}
type ProcessManager interface {
	Start(name string, args ...string) error
	Stop(name string) error
}
type NetworkManager interface{ Mode() string }
type VPNController interface {
	Start() error
	Stop() error
}
