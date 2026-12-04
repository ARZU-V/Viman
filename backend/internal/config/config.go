package config

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
)

type AppConfig struct {
	Server   Server   `mapstructure:"server"`
	Database Database `mapstructure:"database"`
	Agent    Agent    `mapstructure:"agent"`
	Domain   Domain   `mapstructure:"domain"`
	Proxy    Proxy    `mapstructure:"proxy"`
	Webhooks Webhooks `mapstructure:"webhooks"`
}

// Webhooks is the GitHub webhook receiver: a separate listener that serves
// only POST /github, published at https://<subdomain>.<base>.
type Webhooks struct {
	Listen    string `mapstructure:"listen"`
	Subdomain string `mapstructure:"subdomain"`
}

// Domain is where deployed apps are published: <app>.<Base>.
type Domain struct {
	Base string `mapstructure:"base"`
}

// Proxy is the Caddy instance Viman configures through its admin API.
type Proxy struct {
	Enabled    bool   `mapstructure:"enabled"`
	CaddyAdmin string `mapstructure:"caddy_admin"`
	Listen     string `mapstructure:"listen"`
}
type Server struct {
	Host string `mapstructure:"host"`
	Port int    `mapstructure:"port"`
}

type Database struct {
	Path string `mapstructure:"path"`
}
type Agent struct {
	HeartbeatInterval time.Duration `mapstructure:"heartbeat_interval"`
	Timeout           time.Duration `mapstructure:"timeout"`
}

type Config struct {
	HTTPaddress string
}

func load() Config {
	address := os.Getenv("HTTP_ADDR")

	if address == "" {
		fmt.Printf("Address missing from Env; using fallback 8080")
		address = ":8080"
	}
	return Config{
		HTTPaddress: address,
	}
}

func configValidate(cfg *AppConfig) {
	if cfg.Server.Host == "" {
		log.Println("server.host is empty, using default 0.0.0.0")
		cfg.Server.Host = "0.0.0.0"
	}
	if cfg.Server.Port < 1 || cfg.Server.Port > 65535 {
		log.Printf("server.port=%d is invalid, using default 8080", cfg.Server.Port)
		cfg.Server.Port = 8080
	}
	if cfg.Database.Path == "" {
		log.Println("database.path is empty, using default ./data/platform.db")
		cfg.Database.Path = "./data/platform.db"
	}
	if cfg.Agent.HeartbeatInterval <= 0 {
		log.Printf("agent.heartbeat_interval=%v is invalid, using default 15s",
			cfg.Agent.HeartbeatInterval)
		cfg.Agent.HeartbeatInterval = 15 * time.Second
	}
	cfg.Domain.Base = strings.Trim(strings.ToLower(strings.TrimSpace(cfg.Domain.Base)), ".")
	if cfg.Domain.Base == "" {
		log.Println("domain.base is empty, using default arjit.space")
		cfg.Domain.Base = "arjit.space"
	}
	if cfg.Agent.Timeout <= 0 {
		log.Printf("agent.timeout=%v is invalid, using default 10s",
			cfg.Agent.Timeout)
		cfg.Agent.Timeout = 10 * time.Second
	}
}

func ConfigRead() (AppConfig, error) {
	// A new instance of viper
	v := viper.New()

	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath("configs")
	v.AddConfigPath(".")
	v.AddConfigPath("$HOME/.viman")
	v.SetDefault("server.host", "0.0.0.0")
	v.SetDefault("server.port", "8080")
	v.SetDefault("database.path", "./data/platform.db")
	v.SetDefault("agent.heartbeat_interval", "15s")
	v.SetDefault("agent.timeout", "10s")
	v.SetDefault("domain.base", "arjit.space")
	v.SetDefault("proxy.enabled", true)
	v.SetDefault("proxy.caddy_admin", "http://localhost:2019")
	v.SetDefault("proxy.listen", ":80")
	v.SetDefault("webhooks.listen", "127.0.0.1:3001")
	v.SetDefault("webhooks.subdomain", "hooks")
	//Auto check for Env Files
	v.AutomaticEnv()
	v.SetEnvPrefix("env")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	err := v.ReadInConfig()
	if err != nil {
		log.Fatalf("Error in reading the config file: %s", err)
	}
	v.BindEnv("app.name", "APP_NAME")

	host := v.GetString("server.host")
	port := v.GetInt("server.port")
	database := v.GetString("database.path")
	heartbeat_interval := v.GetString("agent.heartbeat_interval")
	timeout := v.GetString("agent.timeout")

	fmt.Printf("Host Name: %s\n", host)
	fmt.Printf("Port Name: %d\n", port)
	fmt.Printf("Database Name: %s\n", database)
	fmt.Printf("HeartBeat_Interval Name: %s\n", heartbeat_interval)
	fmt.Printf("Timeout Name: %s\n", timeout)

	var config AppConfig
	if err := v.Unmarshal(&config, viper.DecodeHook(
		mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
			mapstructure.StringToSliceHookFunc(","),
		),
	)); err != nil {
		log.Fatalf("decoding config: %v", err)
	}
	configValidate(&config)

	fmt.Printf("Config : %v\n", config)
	return config, err
}
