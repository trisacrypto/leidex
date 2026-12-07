package config_test

import (
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/trisacrypto/leidex/pkg/config"
	"go.rtnl.ai/confire"
	"go.rtnl.ai/confire/contest"
	"go.rtnl.ai/confire/validate"
	"go.rtnl.ai/x/rlog"
)

var testEnv = contest.Env{
	"LEIDEX_MAINTENANCE":       "true",
	"LEIDEX_MODE":              "debug",
	"LEIDEX_LOG_LEVEL":         "debug",
	"LEIDEX_CONSOLE_LOG":       "true",
	"LEIDEX_BIND_ADDR":         ":8888",
	"LEIDEX_ALLOWED_ORIGINS":   "http://localhost:8888",
	"LEIDEX_TELEMETRY_ENABLED": "false",
	"OTEL_SERVICE_NAME":        "leidex",
	"GIMLET_OTEL_SERVICE_ADDR": "localhost:8888",
}

var validConfig = config.Config{
	Maintenance:    true,
	Mode:           "debug",
	LogLevel:       rlog.LevelDecoder(slog.LevelDebug),
	ConsoleLog:     true,
	BindAddr:       ":8888",
	AllowedOrigins: []string{"http://localhost:8888"},
	Telemetry: config.TelemetryConfig{
		Enabled:     false,
		ServiceName: "leidex",
		ServiceAddr: "localhost:8888",
	},
}

var defaultConfig = config.Config{
	Maintenance:    false,
	Mode:           "release",
	LogLevel:       rlog.LevelDecoder(slog.LevelInfo),
	ConsoleLog:     false,
	BindAddr:       ":8000",
	AllowedOrigins: []string{"http://localhost:8000"},
	Telemetry: config.TelemetryConfig{
		Enabled:     true,
		ServiceName: "",
		ServiceAddr: "",
	},
}

func TestConfig(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		t.Cleanup(testEnv.Set())

		conf, err := config.New()
		require.NoError(t, err)
		require.Equal(t, validConfig, *conf)
	})

	t.Run("InvalidMode", func(t *testing.T) {
		t.Cleanup(testEnv.Set())

		invalid := contest.Env{
			"LEIDEX_MODE": "invalid",
		}

		errs := map[string]string{
			"LEIDEX_MODE": "invalid configuration: mode gin mode must be one of: release, debug, test",
		}

		for key := range invalid {
			cleanup := invalid.Set(key)

			_, err := config.New()
			require.EqualError(t, err, errs[key])

			cleanup()
		}

	})

	t.Run("Defaults", func(t *testing.T) {
		// Ensure no configuration is set in the environment so defaults are used.
		t.Cleanup(testEnv.Clear())

		conf, err := config.New()
		require.NoError(t, err)
		require.Equal(t, defaultConfig, *conf)
	})

	t.Run("ParseError", func(t *testing.T) {
		t.Cleanup(testEnv.Set())

		invalid := contest.Env{
			"LEIDEX_MAINTENANCE":       "notabool",
			"LEIDEX_LOG_LEVEL":         "notalevel",
			"LEIDEX_CONSOLE_LOG":       "notabool",
			"LEIDEX_TELEMETRY_ENABLED": "notabool",
		}

		for key := range invalid {
			cleanup := invalid.Set(key)

			conf, err := config.New()
			require.Error(t, err, "expected parse error for %s", key)
			require.True(t, confire.IsParseError(err), "expected parse error for %s, got: %s", key, err)
			require.Nil(t, conf, "expected no config to be returned for %s", key)

			cleanup()
		}
	})
}

func TestValidate(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		for _, mode := range []string{gin.ReleaseMode, gin.DebugMode, gin.TestMode} {
			conf := validConfig
			conf.Mode = mode
			require.NoError(t, conf.Validate(), "expected mode %q to be valid", mode)
		}
	})

	t.Run("Invalid", func(t *testing.T) {
		for _, mode := range []string{"", "invalid", "testing", "RELEASE", " debug"} {
			conf := validConfig
			conf.Mode = mode

			err := conf.Validate()
			require.EqualError(t, err, "invalid configuration: mode gin mode must be one of: release, debug, test", "expected mode %q to be invalid", mode)
			require.True(t, confire.IsInvalidConfig(err), "expected a confire invalid config error for mode %q", mode)
		}
	})

	t.Run("Process", func(t *testing.T) {
		// Regression: confire must discover and call Validate() when processing the
		// config; e.g. Validate() must be defined on the Config value receiver.
		var _ validate.Validator = config.Config{}

		conf := validConfig
		conf.Mode = "invalid"
		require.EqualError(t, validate.Validate(&conf), "invalid configuration: mode gin mode must be one of: release, debug, test")
	})
}

func TestGet(t *testing.T) {
	t.Run("Load", func(t *testing.T) {
		config.Reset()
		t.Cleanup(config.Reset)
		t.Cleanup(testEnv.Set())

		conf, err := config.Get()
		require.NoError(t, err)
		require.Equal(t, validConfig, conf)

		// The config should only be loaded from the environment once.
		t.Setenv("LEIDEX_BIND_ADDR", ":9999")
		t.Setenv("LEIDEX_MODE", "invalid")

		conf, err = config.Get()
		require.NoError(t, err)
		require.Equal(t, validConfig, conf)
		require.Equal(t, validConfig, config.MustGet())
	})

	t.Run("Invalid", func(t *testing.T) {
		config.Reset()
		t.Cleanup(config.Reset)
		t.Cleanup(testEnv.Set())
		t.Setenv("LEIDEX_MODE", "invalid")

		conf, err := config.Get()
		require.EqualError(t, err, "invalid configuration: mode gin mode must be one of: release, debug, test")
		require.Equal(t, config.Config{}, conf)

		// The error should be sticky until the config is reset or set, even if the
		// environment is fixed, since the config is only loaded once.
		t.Setenv("LEIDEX_MODE", "debug")

		conf, err = config.Get()
		require.EqualError(t, err, "invalid configuration: mode gin mode must be one of: release, debug, test")
		require.Equal(t, config.Config{}, conf)
		require.Panics(t, func() { config.MustGet() })
	})

	t.Run("Set", func(t *testing.T) {
		config.Reset()
		t.Cleanup(config.Reset)

		// Set an invalid environment to ensure the environment is never loaded.
		t.Cleanup(testEnv.Set())
		t.Setenv("LEIDEX_MODE", "invalid")

		expected := config.Config{
			Mode:           gin.TestMode,
			BindAddr:       "127.0.0.1:0",
			AllowedOrigins: []string{"https://example.com"},
		}

		config.Set(expected)

		conf, err := config.Get()
		require.NoError(t, err)
		require.Equal(t, expected, conf)
		require.Equal(t, expected, config.MustGet())

		// Set should override a previously loaded config.
		config.Set(validConfig)
		require.Equal(t, validConfig, config.MustGet())

		// Modifying the returned config should not modify the package config.
		conf = config.MustGet()
		conf.BindAddr = ":1234"
		require.Equal(t, validConfig, config.MustGet())
	})

	t.Run("Reset", func(t *testing.T) {
		config.Reset()
		t.Cleanup(config.Reset)
		t.Cleanup(testEnv.Set())

		// Reset should clear a previously set config and reload from the environment.
		config.Set(config.Config{Mode: gin.TestMode})
		require.Equal(t, config.Config{Mode: gin.TestMode}, config.MustGet())

		config.Reset()
		require.Equal(t, validConfig, config.MustGet())

		// Reset should clear a previous load error and reload from the environment.
		config.Reset()
		t.Setenv("LEIDEX_MODE", "invalid")
		_, err := config.Get()
		require.Error(t, err)

		config.Reset()
		t.Setenv("LEIDEX_MODE", "debug")
		conf, err := config.Get()
		require.NoError(t, err)
		require.Equal(t, validConfig, conf)
	})

	t.Run("Concurrent", func(t *testing.T) {
		config.Reset()
		t.Cleanup(config.Reset)
		t.Cleanup(testEnv.Set())

		var wg sync.WaitGroup
		for range 16 {
			wg.Go(func() {
				conf, err := config.Get()
				assert.NoError(t, err)
				assert.Equal(t, validConfig, conf)
			})
		}
		wg.Wait()
	})
}

func TestCORS(t *testing.T) {
	conf := validConfig
	conf.AllowedOrigins = []string{"http://localhost:8888", "https://example.com"}

	cors := conf.CORS()
	require.NoError(t, cors.Validate(), "expected the cors config to be valid")
	require.Equal(t, conf.AllowedOrigins, cors.AllowOrigins)
	require.False(t, cors.AllowAllOrigins)
	require.False(t, cors.AllowCredentials)
	require.False(t, cors.AllowWildcard)
	require.ElementsMatch(t, []string{"GET", "HEAD", "OPTIONS"}, cors.AllowMethods, "expected only read-only methods to be allowed")
	require.ElementsMatch(t, []string{"Origin", "Content-Length", "Content-Type"}, cors.AllowHeaders)
	require.ElementsMatch(t, []string{"Content-Length", "Access-Control-Allow-Origin"}, cors.ExposeHeaders)
	require.Equal(t, 48*time.Hour, cors.MaxAge)

	t.Run("Defaults", func(t *testing.T) {
		cors := defaultConfig.CORS()
		require.NoError(t, cors.Validate(), "expected the default cors config to be valid")
		require.Equal(t, []string{"http://localhost:8000"}, cors.AllowOrigins)
	})
}
