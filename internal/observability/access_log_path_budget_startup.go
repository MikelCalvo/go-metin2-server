package observability

import (
	"errors"
	"os"
	"strings"
	"time"
)

const (
	accessLogPathBudgetEnvShared = "METIN2_ACCESS_LOG_PATH_BUDGETS"
	accessLogPathBudgetEnvAuthd  = "METIN2_AUTHD_ACCESS_LOG_PATH_BUDGETS"
	accessLogPathBudgetEnvGamed  = "METIN2_GAMED_ACCESS_LOG_PATH_BUDGETS"
	maxStartupPathBudgetBytes    = 4096
	maxStartupPathBudgets        = 32
)

var errAccessLogPathBudgetsRefused = errors.New("access log path budgets refused")

// ConfigureStartupAccessLogPathBudgets replaces the path budgets before serving.
// A present service-specific value takes precedence, including a blank value.
// The entire bounded list is validated before replacing the copied budget map.
func ConfigureStartupAccessLogPathBudgets(serviceName string) error {
	var serviceKey string
	switch strings.ToLower(strings.TrimSpace(serviceName)) {
	case "authd":
		serviceKey = accessLogPathBudgetEnvAuthd
	case "gamed":
		serviceKey = accessLogPathBudgetEnvGamed
	}
	raw, found := os.LookupEnv(serviceKey)
	if serviceKey == "" || !found {
		raw = os.Getenv(accessLogPathBudgetEnvShared)
	}
	if len(raw) > maxStartupPathBudgetBytes {
		return errAccessLogPathBudgetsRefused
	}
	if strings.TrimSpace(raw) == "" {
		SetAccessLogPathBudgets(nil)
		return nil
	}
	entries := strings.Split(raw, ",")
	if len(entries) > maxStartupPathBudgets {
		return errAccessLogPathBudgetsRefused
	}
	budgets := make(map[string]time.Duration, len(entries))
	for _, entry := range entries {
		path, duration, ok := strings.Cut(entry, "=")
		key, valid := metricsPathKey(path)
		every, err := time.ParseDuration(duration)
		if !ok || !valid || key != path || err != nil || every <= 0 {
			return errAccessLogPathBudgetsRefused
		}
		if _, duplicate := budgets[path]; duplicate {
			return errAccessLogPathBudgetsRefused
		}
		budgets[path] = every
	}
	SetAccessLogPathBudgets(budgets)
	return nil
}
