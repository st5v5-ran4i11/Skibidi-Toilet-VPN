package config

import (
	"errors"
	"os"

	"gopkg.in/yaml.v3"
)

type ProfileSettings struct {
	ParseWorkers      int      `yaml:"parser_workers"`
	FetcherWorkers    int      `yaml:"fetcher_workers"`
	TCPWorkers        int      `yaml:"tcp_workers"`
	TCPTimeoutMs      int      `yaml:"tcp_timeout_ms"`
	DeepNodesParallel int      `yaml:"deep_nodes_parallel"`
	DeepTimeoutSec    int      `yaml:"deep_timeout_sec"`
	MaxOutputLimit    int      `yaml:"max_output_limit"`
	StableOutputLimit int      `yaml:"stable_output_limit"`
	EnabledServices   []string `yaml:"enabled_services"`
}

type Config struct {
	App struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	} `yaml:"app"`

	Paths struct {
		Data   string `yaml:"data"`
		Logs   string `yaml:"logs"`
		Output string `yaml:"output"`
	} `yaml:"paths"`

	NetworkMode    string            `yaml:"network_mode"`
	RunShareServer bool              `yaml:"run_share_server"`
	AllServices    map[string]string `yaml:"all_services"`

	Fetcher struct {
		Timeout    int    `yaml:"timeout"`
		RawPath    string `yaml:"raw_path"`
		OutputFile string `yaml:"output_file"`
	} `yaml:"fetcher"`

	HomeProfile   ProfileSettings `yaml:"home_profile"`
	MobileProfile ProfileSettings `yaml:"mobile_profile"`
}

func (c *Config) GetActiveProfile() ProfileSettings {
	if c.NetworkMode == "mobile" {
		return c.MobileProfile
	}
	return c.HomeProfile
}

// GetDeepWorkersCount вычисляет воркеры с ограничением сверху (Максимум 25 процессов),
// чтобы защитить операционную систему от исчерпания сокетов и сетевых дескрипторов.
func (c *Config) GetDeepWorkersCount() int {
	profile := c.GetActiveProfile()
	count := profile.DeepNodesParallel

	// Один Deep Check уже проверяет все включённые сервисы параллельно
	// внутри одного sing-box процесса, поэтому умножать число процессов
	// на количество сервисов больше нельзя.
	if count > 25 {
		return 25
	}
	if count <= 0 {
		return 4
	}
	return count
}

// Validate проверяет критически важные параметры на нулевые значения,
// предотвращая деление на ноль и бесконечные циклы в конвейере.
func (c *Config) Validate() error {
	p := c.GetActiveProfile()
	if p.ParseWorkers <= 0 || p.FetcherWorkers <= 0 || p.TCPWorkers <= 0 {
		return errors.New("критическая ошибка конфигурации: число воркеров (parser/fetcher/tcp) должно быть больше 0")
	}
	if p.TCPTimeoutMs <= 0 {
		return errors.New("критическая ошибка конфигурации: tcp_timeout_ms не может быть равен нулю")
	}
	if p.DeepTimeoutSec <= 0 {
		return errors.New("критическая ошибка конфигурации: deep_timeout_sec не может быть равен нулю")
	}
	if len(p.EnabledServices) == 0 {
		return errors.New("критическая ошибка конфигурации: должен быть включён хотя бы один сервис для Deep Check")
	}
	for _, service := range p.EnabledServices {
		if _, ok := c.AllServices[service]; !ok {
			return errors.New("критическая ошибка конфигурации: неизвестный сервис: " + service)
		}
	}
	return nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	err = yaml.Unmarshal(data, &cfg)
	if err != nil {
		return nil, err
	}

	// Запускаем валидацию данных сразу после чтения
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

func LoadSources(path string) (*SourcesConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg SourcesConfig
	err = yaml.Unmarshal(data, &cfg)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}
