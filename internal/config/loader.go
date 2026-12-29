package config

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kranz-org/kranz/internal/shell"
	"gopkg.in/yaml.v3"
)

// Load parses one configuration file and expands ${VAR} environment values.
func Load(path string) (*Config, error) {
	return LoadFiles([]string{path})
}

// LoadFiles loads and merges configuration files from left to right. Later
// files override scalar fields and merge environment/dependency maps while
// preserving the remainder of an existing service definition.
func LoadFiles(paths []string) (*Config, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("at least one configuration file is required")
	}
	var merged *Config
	basePath := paths[0]
	for _, path := range paths {
		cfg, err := loadFile(path, basePath)
		if err != nil {
			return nil, err
		}
		if merged == nil {
			merged = cfg
		} else if err := mergeConfig(merged, cfg); err != nil {
			return nil, fmt.Errorf("merge %s: %w", path, err)
		}
		merged.Paths = append(merged.Paths, path)
	}
	return finalizeConfig(merged)
}

// LoadBytes interprets a proposed file exactly as if it were at path,
// including format detection, relative paths and the adjacent .env file.
func LoadBytes(path string, data []byte) (*Config, error) {
	cfg, err := parseFile(path, path, data)
	if err != nil {
		return nil, err
	}
	cfg.Paths = append(cfg.Paths, path)
	return finalizeConfig(cfg)
}

func finalizeConfig(merged *Config) (*Config, error) {
	merged.Defaults.Env = mergeStringMap(merged.dotenvEnv, merged.Defaults.Env)
	if err := applyDefaults(merged); err != nil {
		return nil, err
	}
	if err := Validate(merged); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}
	return merged, nil
}

func loadFile(path, basePath string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	return parseFile(path, basePath, data)
}

func parseFile(path, basePath string, data []byte) (*Config, error) {
	dotenvPath := filepath.Join(filepath.Dir(basePath), ".env")
	dotenv, err := readDotEnv(dotenvPath)
	if err != nil {
		return nil, fmt.Errorf("read .env for %s: %w", path, err)
	}
	var cfg *Config
	if isProcfilePath(path) {
		cfg, err = parseProcfile(path, data)
	} else {
		format, detectErr := detectFormat(data)
		if detectErr != nil {
			return nil, detectErr
		}
		expanded := []byte(os.Expand(string(data), envExpander(dotenv)))
		switch format {
		case SourceProcessCompose:
			// Process Compose resolves paths in every override relative to the
			// first file in the merge set.
			cfg, err = loadProcessCompose(expanded, basePath)
		default:
			cfg, err = loadNative(expanded)
		}
	}
	if err != nil {
		return nil, err
	}
	if err := normalizeServiceStartSyntax(cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	dotenv = dotenvWithoutHostOverrides(dotenv)
	cfg.explicitEnv = mergeStringMap(nil, cfg.Defaults.Env)
	cfg.dotenvEnv = mergeStringMap(nil, dotenv)
	cfg.dotenvPaths = []string{dotenvPath}
	cfg.WatchPaths = appendUniqueString(cfg.WatchPaths, dotenvPath)
	return cfg, nil
}

// envExpander expands ${VAR} with the process environment taking precedence
// over an adjacent dotenv file. A base file and an override read through the
// same helper so they cannot disagree about a variable that only one of them
// can see.
func envExpander(dotenv map[string]string) func(string) string {
	return func(name string) string {
		// "$$" is the escape: expansion runs over the whole file before it is
		// parsed, so without one a shell variable written in a command would
		// be silently emptied and the command would keep running, wrong.
		if name == "$" {
			return "$"
		}
		if value, ok := os.LookupEnv(name); ok {
			return value
		}
		return dotenv[name]
	}
}

func dotenvWithoutHostOverrides(dotenv map[string]string) map[string]string {
	result := make(map[string]string, len(dotenv))
	for name, value := range dotenv {
		if _, exists := os.LookupEnv(name); !exists {
			result[name] = value
		}
	}
	return result
}

func isProcfilePath(path string) bool {
	base := filepath.Base(path)
	return base == "Procfile" || base == "Procfile.dev"
}

func mergeConfig(base, override *Config) error {
	baseSource := base.Source
	overrideSource := override.Source
	if baseSource != overrideSource &&
		(baseSource == SourceProcessCompose || overrideSource == SourceProcessCompose) {
		return fmt.Errorf("cannot mix %s and %s formats", base.Source, override.Source)
	}
	if override.Project != "" && (overrideSource != SourceProcfile || base.Project == "") {
		base.Project = override.Project
	}
	if override.Version != "" {
		base.Version = override.Version
	}
	if override.Runtime.Name != "" {
		base.Runtime.Name = override.Runtime.Name
	}
	if override.UI.Theme != "" {
		base.UI.Theme = override.UI.Theme
	}
	if override.UI.Accent != "" {
		base.UI.Accent = override.UI.Accent
	}
	if override.UI.Background != "" {
		base.UI.Background = override.UI.Background
	}
	if override.UI.ColorMode != "" {
		base.UI.ColorMode = override.UI.ColorMode
	}
	if override.UI.Logs != nil {
		value := *override.UI.Logs
		base.UI.Logs = &value
	}
	mergeDefaults(&base.Defaults, override.Defaults)
	if len(override.Connections) > 0 {
		if base.Connections == nil {
			base.Connections = make(map[string]Connection, len(override.Connections))
		}
		for name, conn := range override.Connections {
			base.Connections[name] = conn
		}
	}
	if len(override.Compose) > 0 {
		if base.Compose == nil {
			base.Compose = make(map[string]ComposeStack, len(override.Compose))
		}
		for _, name := range override.ComposeNames() {
			if _, exists := base.Compose[name]; !exists {
				base.ComposeOrder = append(base.ComposeOrder, name)
			}
			base.Compose[name] = override.Compose[name]
		}
	}
	if base.Services == nil {
		base.Services = make(map[string]Service)
	}
	for _, name := range override.ServiceNames() {
		incoming := override.Services[name]
		if current, exists := base.Services[name]; exists {
			base.Services[name] = mergeService(current, incoming, base.Source == SourceProcessCompose)
		} else {
			base.Services[name] = incoming
			base.ServiceOrder = append(base.ServiceOrder, name)
		}
	}
	if base.ActionGroups == nil {
		base.ActionGroups = make(map[string]ActionGroup)
	}
	for _, name := range override.ActionGroupNames() {
		incoming := override.ActionGroups[name]
		if current, exists := base.ActionGroups[name]; exists {
			base.ActionGroups[name] = mergeActionGroup(current, incoming)
		} else {
			base.ActionGroups[name] = incoming
			base.ActionGroupOrder = append(base.ActionGroupOrder, name)
		}
	}
	if baseSource == SourceKranz || overrideSource == SourceKranz {
		base.Source = SourceKranz
	}
	base.Diagnostics = append(base.Diagnostics, override.Diagnostics...)
	base.dotenvEnv = mergeStringMap(base.dotenvEnv, override.dotenvEnv)
	for _, path := range override.dotenvPaths {
		base.dotenvPaths = appendUniqueString(base.dotenvPaths, path)
	}
	base.explicitEnv = mergeStringMap(base.explicitEnv, override.explicitEnv)
	for _, path := range override.WatchPaths {
		base.WatchPaths = appendUniqueString(base.WatchPaths, path)
	}
	return nil
}

func mergeDefaults(base *Defaults, override Defaults) {
	if override.Dir != "" {
		base.Dir = override.Dir
	}
	if override.Shell != "" {
		base.Shell = override.Shell
	}
	base.Env = mergeStringMap(base.Env, override.Env)
	if len(override.EnvFiles) > 0 {
		base.EnvFiles = append([]string(nil), override.EnvFiles...)
	}
}

func mergeService(base, override Service, mergeDependencies bool) Service {
	if override.UI.Logs != nil {
		value := *override.UI.Logs
		base.UI.Logs = &value
	}
	base.Lifecycle = mergeLifecycle(base.Lifecycle, override.Lifecycle)
	if override.Supervision != "" {
		base.Supervision = override.Supervision
	}
	if override.StopOnExit != nil {
		value := *override.StopOnExit
		base.StopOnExit = &value
	}
	if override.Description != "" {
		base.Description = override.Description
	}
	if override.Connection != "" {
		base.Connection = override.Connection
	}
	if override.Docker != nil {
		cp := *override.Docker
		cp.Files = append([]string(nil), override.Docker.Files...)
		base.Docker = &cp
	}
	if len(override.Forward) > 0 {
		base.Forward = append([]string(nil), override.Forward...)
	}
	if override.ComposeRuntime != nil {
		cp := *override.ComposeRuntime
		cp.SSH = cloneSSHConfig(override.ComposeRuntime.SSH)
		cp.WSL = cloneWSLConfig(override.ComposeRuntime.WSL)
		cp.Docker = cloneDockerConfig(override.ComposeRuntime.Docker)
		cp.Files = append([]string(nil), override.ComposeRuntime.Files...)
		cp.StackServices = append([]string(nil), override.ComposeRuntime.StackServices...)
		base.ComposeRuntime = &cp
	}
	if override.ContainerRuntime != nil {
		cp := *override.ContainerRuntime
		cp.SSH = cloneSSHConfig(override.ContainerRuntime.SSH)
		cp.WSL = cloneWSLConfig(override.ContainerRuntime.WSL)
		cp.Docker = cloneDockerConfig(override.ContainerRuntime.Docker)
		base.ContainerRuntime = &cp
	}
	if override.ForwardRuntime != nil {
		cp := *override.ForwardRuntime
		cp.SSH = cloneSSHConfig(override.ForwardRuntime.SSH)
		cp.Forwards = append([]ForwardSpec(nil), override.ForwardRuntime.Forwards...)
		base.ForwardRuntime = &cp
	}
	if override.RemoteRuntime != nil {
		cp := *override.RemoteRuntime
		cp.SSH = cloneSSHConfig(override.RemoteRuntime.SSH)
		cp.WSL = cloneWSLConfig(override.RemoteRuntime.WSL)
		cp.Docker = cloneDockerConfig(override.RemoteRuntime.Docker)
		base.RemoteRuntime = &cp
	}
	if override.Dir != "" {
		base.Dir = override.Dir
	}
	if override.Shell != "" {
		base.Shell = override.Shell
	}
	if len(override.Ports) > 0 {
		base.Ports = append([]int(nil), override.Ports...)
	}
	if override.DetectPorts != nil {
		value := *override.DetectPorts
		base.DetectPorts = &value
	}
	if len(override.Tags) > 0 {
		base.Tags = append([]string(nil), override.Tags...)
	}
	// Prerequisites are an ordered sequence, so a later layer replaces the whole
	// list rather than appending to it. Appending would make the effective order
	// depend on file order in a way the reader cannot see from one file.
	if len(override.BeforeStart) > 0 {
		base.BeforeStart = append([]Prerequisite(nil), override.BeforeStart...)
	}
	if len(override.DependsOn) > 0 {
		if mergeDependencies {
			for _, dependency := range override.DependsOn {
				base.DependsOn = appendUniqueString(base.DependsOn, dependency)
			}
		} else {
			base.DependsOn = append([]string(nil), override.DependsOn...)
		}
	}
	if len(override.DependencyConditions) > 0 {
		if !mergeDependencies || base.DependencyConditions == nil {
			base.DependencyConditions = make(map[string]DependencyConfig)
		}
		for dependency, condition := range override.DependencyConditions {
			base.DependencyConditions[dependency] = condition
		}
	}
	base.Env = mergeStringMap(base.Env, override.Env)
	if len(override.EnvFiles) > 0 {
		base.EnvFiles = append([]string(nil), override.EnvFiles...)
	}
	if override.HealthCheck != nil {
		base.HealthCheck = override.HealthCheck
	}
	if override.ReadyLogLine != "" {
		base.ReadyLogLine = override.ReadyLogLine
	}
	if override.Availability != (AvailabilityConfig{}) {
		if override.Availability.Restart != "" {
			base.Availability.Restart = override.Availability.Restart
		}
		if override.Availability.Backoff != 0 {
			base.Availability.Backoff = override.Availability.Backoff
		}
		if override.Availability.MaxRestarts != 0 {
			base.Availability.MaxRestarts = override.Availability.MaxRestarts
		}
		if override.Availability.ExitOnEnd {
			base.Availability.ExitOnEnd = true
		}
		if override.Availability.ExitOnSkipped {
			base.Availability.ExitOnSkipped = true
		}
	}
	if override.Shutdown != (ShutdownConfig{}) {
		if override.Shutdown.Command != "" {
			base.Shutdown.Command = override.Shutdown.Command
		}
		if override.Shutdown.Timeout != 0 {
			base.Shutdown.Timeout = override.Shutdown.Timeout
		}
		if override.Shutdown.Signal != 0 {
			base.Shutdown.Signal = override.Shutdown.Signal
		}
		if override.Shutdown.ParentOnly {
			base.Shutdown.ParentOnly = true
		}
	}
	if len(override.SuccessExitCodes) > 0 {
		base.SuccessExitCodes = append([]int(nil), override.SuccessExitCodes...)
	}
	if override.disabledSet || override.Disabled {
		base.Disabled = override.Disabled
		base.disabledSet = true
	}
	if override.DisableDotenv {
		base.DisableDotenv = true
	}
	base.Actions, base.ActionOrder = mergeActions(base.Actions, base.ActionOrder, override.Actions, override.ActionNames())
	return base
}

func mergeLifecycle(base, override LifecycleConfig) LifecycleConfig {
	base.Start = mergeActionPointer(base.Start, override.Start)
	base.Stop = mergeActionPointer(base.Stop, override.Stop)
	base.Logs = mergeActionPointer(base.Logs, override.Logs)
	if override.Status != nil {
		if base.Status == nil {
			status := *override.Status
			base.Status = &status
		} else {
			status := mergeLifecycleStatus(*base.Status, *override.Status)
			base.Status = &status
		}
	}
	return base
}

func mergeActionPointer(base, override *Action) *Action {
	if override == nil {
		return base
	}
	if base == nil {
		value := *override
		return &value
	}
	value := mergeAction(*base, *override)
	return &value
}

func mergeLifecycleStatus(base, override LifecycleStatusConfig) LifecycleStatusConfig {
	base.CheckConfig = mergeCheckConfig(base.CheckConfig, override.CheckConfig)
	if override.StoppedInterval != 0 {
		base.StoppedInterval = override.StoppedInterval
	}
	if len(override.RunningExitCodes) > 0 {
		base.RunningExitCodes = append([]int(nil), override.RunningExitCodes...)
	}
	if len(override.StoppedExitCodes) > 0 {
		base.StoppedExitCodes = append([]int(nil), override.StoppedExitCodes...)
	}
	return base
}

func mergeCheckConfig(base, override CheckConfig) CheckConfig {
	if override.Type != "" {
		base.Type = override.Type
	}
	if override.URL != "" {
		base.URL = override.URL
	}
	if override.Port != 0 {
		base.Port = override.Port
	}
	if override.PortFrom != "" {
		base.PortFrom = override.PortFrom
	}
	if override.DetectedPortIndex != nil {
		value := *override.DetectedPortIndex
		base.DetectedPortIndex = &value
	}
	if override.Command != "" {
		base.Command = override.Command
	}
	if len(override.Headers) > 0 {
		base.Headers = mergeStringMap(base.Headers, override.Headers)
	}
	if override.StatusCode != 0 {
		base.StatusCode = override.StatusCode
	}
	if override.InitialDelay != 0 {
		base.InitialDelay = override.InitialDelay
	}
	if override.Interval != 0 {
		base.Interval = override.Interval
	}
	if override.Timeout != 0 {
		base.Timeout = override.Timeout
	}
	if override.FailureThreshold != 0 {
		base.FailureThreshold = override.FailureThreshold
	}
	return base
}

func mergeActionGroup(base, override ActionGroup) ActionGroup {
	if override.Description != "" {
		base.Description = override.Description
	}
	if override.Dir != "" {
		base.Dir = override.Dir
	}
	if override.Shell != "" {
		base.Shell = override.Shell
	}
	base.Env = mergeStringMap(base.Env, override.Env)
	if len(override.EnvFiles) > 0 {
		base.EnvFiles = append([]string(nil), override.EnvFiles...)
	}
	base.Actions, base.ActionOrder = mergeActions(base.Actions, base.ActionOrder, override.Actions, override.ActionNames())
	return base
}

func mergeActions(base map[string]Action, baseOrder []string, override map[string]Action, overrideOrder []string) (map[string]Action, []string) {
	if base == nil && len(override) > 0 {
		base = make(map[string]Action, len(override))
	}
	for _, name := range overrideOrder {
		incoming := override[name]
		if current, exists := base[name]; exists {
			base[name] = mergeAction(current, incoming)
		} else {
			base[name] = incoming
			baseOrder = append(baseOrder, name)
		}
	}
	return base, baseOrder
}

func mergeAction(base, override Action) Action {
	// The command group is atomic: an override that names any of command, run,
	// argv, or params replaces the whole execution declaration, so a render can
	// never pair an argument vector from one layer with a schema from another.
	if override.Command != "" || len(override.Run) > 0 || len(override.Argv) > 0 || len(override.Params) > 0 {
		base.Command = override.Command
		base.Run = append(ArgvList(nil), override.Run...)
		base.Argv = append(ArgvList(nil), override.Argv...)
		base.Params = cloneActionParams(override.Params)
		base.ParamOrder = append([]string(nil), override.ParamOrder...)
	}
	if override.Description != "" {
		base.Description = override.Description
	}
	if override.Dir != "" {
		base.Dir = override.Dir
	}
	if override.Shell != "" {
		base.Shell = override.Shell
	}
	base.Env = mergeStringMap(base.Env, override.Env)
	if len(override.EnvFiles) > 0 {
		base.EnvFiles = append([]string(nil), override.EnvFiles...)
	}
	if override.Timeout != 0 {
		base.Timeout = override.Timeout
	}
	if override.Confirm != nil {
		value := *override.Confirm
		base.Confirm = &value
	}
	if override.Interactive != nil {
		value := *override.Interactive
		base.Interactive = &value
	}
	return base
}

func cloneActionParams(params map[string]ActionParam) map[string]ActionParam {
	if params == nil {
		return nil
	}
	cloned := make(map[string]ActionParam, len(params))
	for name, param := range params {
		cloned[name] = param
	}
	return cloned
}

func mergeStringMap(base, override map[string]string) map[string]string {
	result := make(map[string]string, len(base)+len(override))
	for key, value := range base {
		result[key] = value
	}
	for key, value := range override {
		result[key] = value
	}
	return result
}

func loadNative(data []byte) (*Config, error) {
	var cfg Config
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse Kranz YAML: %w", err)
	}
	cfg.Source = SourceKranz
	recordDeclarationOrder(&cfg, data)
	return &cfg, nil
}

// recordDeclarationOrder captures the document ordering of services, action
// groups, and the actions each of them owns.
func recordDeclarationOrder(cfg *Config, data []byte) {
	cfg.ComposeOrder = mappingKeyOrder(data, "compose")
	cfg.ServiceOrder = mappingKeyOrder(data, "services")
	for name, service := range cfg.Services {
		service.ActionOrder = mappingKeyOrder(data, "services", name, "actions")
		for actionName, action := range service.Actions {
			action.ParamOrder = mappingKeyOrder(data, "services", name, "actions", actionName, "params")
			service.Actions[actionName] = action
		}
		cfg.Services[name] = service
	}
	cfg.ActionGroupOrder = mappingKeyOrder(data, "action_groups")
	for name, group := range cfg.ActionGroups {
		group.ActionOrder = mappingKeyOrder(data, "action_groups", name, "actions")
		for actionName, action := range group.Actions {
			action.ParamOrder = mappingKeyOrder(data, "action_groups", name, "actions", actionName, "params")
			group.Actions[actionName] = action
		}
		cfg.ActionGroups[name] = group
	}
}

// mappingKeyOrder returns the keys of the mapping reached by following path
// from the document root, in declaration order. Every source format decodes
// services and actions into maps, so the document itself is the only place the
// author's ordering survives.
func mappingKeyOrder(data []byte, path ...string) []string {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil
	}
	if len(document.Content) == 0 {
		return nil
	}
	node := document.Content[0]
	for _, section := range path {
		child := mappingValue(node, section)
		if child == nil {
			return nil
		}
		node = child
	}
	if node.Kind != yaml.MappingNode {
		return nil
	}
	keys := make([]string, 0, len(node.Content)/2)
	for index := 0; index+1 < len(node.Content); index += 2 {
		keys = append(keys, node.Content[index].Value)
	}
	return keys
}

func normalizeServiceStartSyntax(cfg *Config) error {
	for name, service := range cfg.Services {
		if service.Command != "" && service.Lifecycle.Start != nil {
			return fmt.Errorf("service %q: command conflicts with lifecycle.start", name)
		}
		if service.Command != "" {
			service.Lifecycle.Start = &Action{Command: service.Command}
		}
		cfg.Services[name] = service
	}
	return nil
}

func detectFormat(data []byte) (SourceFormat, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return "", fmt.Errorf("parse YAML: %w", err)
	}
	if len(document.Content) == 0 || len(document.Content[0].Content) == 0 {
		return "", fmt.Errorf("configuration is empty")
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return "", fmt.Errorf("configuration root must be a mapping")
	}
	hasServices, hasProcesses := false, false
	for index := 0; index+1 < len(root.Content); index += 2 {
		switch root.Content[index].Value {
		case "services":
			hasServices = true
		case "processes":
			hasProcesses = true
		}
	}
	if hasServices && hasProcesses {
		return "", fmt.Errorf("configuration cannot contain both 'services' and 'processes'")
	}
	if hasProcesses {
		return SourceProcessCompose, nil
	}
	return SourceKranz, nil
}

// Discover finds a supported project config without confusing Docker Compose files.
func Discover(directory string) (string, error) {
	if directory == "" {
		directory = "."
	}
	for _, name := range supportedConfigNames() {
		path := filepath.Join(directory, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("no supported configuration found in %s (looked for %s)", directory, strings.Join(supportedConfigNames(), ", "))
}

// PreferredConfigName selects the same per-directory source that discovery
// would choose from the available supported file names.
func PreferredConfigName(names []string) string {
	available := make(map[string]bool, len(names))
	for _, name := range names {
		available[name] = true
	}
	for _, name := range supportedConfigNames() {
		if available[name] {
			return name
		}
	}
	return ""
}

// DiscoverFiles returns the primary project configuration and the conventional
// Process Compose override file when one is present.
func DiscoverFiles(directory string) ([]string, error) {
	primary, err := Discover(directory)
	if err != nil {
		return nil, err
	}
	result := []string{primary}
	base := filepath.Base(primary)
	if base != "process-compose.yaml" && base != "process-compose.yml" {
		return result, nil
	}
	extension := filepath.Ext(base)
	override := filepath.Join(filepath.Dir(primary), "process-compose.override"+extension)
	if info, statErr := os.Stat(override); statErr == nil && !info.IsDir() {
		result = append(result, override)
	}
	return result, nil
}

// applyDefaults fills values omitted by individual services.
func applyDefaults(cfg *Config) error {
	if err := expandConnectionsAndCompose(cfg); err != nil {
		return err
	}
	defDir := cfg.Defaults.Dir
	if defDir == "" {
		defDir = "."
	}
	defShell := cfg.Defaults.Shell
	if defShell == "" {
		defShell = shell.DefaultServiceShell()
	}

	for name, svc := range cfg.Services {
		if svc.Dir == "" {
			svc.Dir = defDir
		}
		if svc.Shell == "" {
			svc.Shell = defShell
		}
		if svc.Supervision == "" {
			svc.Supervision = SupervisionProcess
		}
		if cfg.Source == SourceProcessCompose {
			if svc.Availability.Restart != "" && svc.Availability.Backoff == 0 {
				svc.Availability.Backoff = time.Second
			}
			if svc.Shutdown.Timeout == 0 {
				svc.Shutdown.Timeout = 10 * time.Second
			}
			if svc.Shutdown.Signal == 0 {
				svc.Shutdown.Signal = 15
			}
		}
		// Keep the file sources separate from explicit values for future launches.
		if svc.environment == nil {
			defaults := &environmentSpec{values: inlineEnvironmentDefaults(cfg), dotenv: append([]string(nil), cfg.dotenvPaths...), skipDotenv: svc.DisableDotenv}
			svc.environment = &environmentSpec{parent: defaults, files: resolvedServiceEnvFiles(cfg, svc), values: cloneStringMap(svc.Env)}
		}
		var err error
		svc.Env, err = svc.environment.resolve()
		if err != nil {
			return fmt.Errorf("service %q env files: %w", name, err)
		}
		for dependency := range svc.DependencyConditions {
			if !containsString(svc.DependsOn, dependency) {
				svc.DependsOn = append(svc.DependsOn, dependency)
			}
		}
		for _, path := range resolvedServiceEnvFiles(cfg, svc) {
			cfg.WatchPaths = appendUniqueString(cfg.WatchPaths, path)
		}
		sort.Strings(svc.DependsOn)
		// Expand host environment references after all layers have been merged.
		for k, v := range svc.Env {
			svc.Env[k] = os.ExpandEnv(v)
		}

		// Apply timing defaults independently to readiness and liveness probes.
		if svc.HealthCheck != nil {
			applyCheckDefaults(svc.HealthCheck.Readiness)
			applyCheckDefaults(svc.HealthCheck.Liveness)
		}
		if svc.Lifecycle.Status != nil {
			applyCheckDefaults(&svc.Lifecycle.Status.CheckConfig)
			if len(svc.Lifecycle.Status.RunningExitCodes) == 0 {
				svc.Lifecycle.Status.RunningExitCodes = []int{0}
			}
			// StoppedExitCodes stays empty when unset. An empty set means "every
			// other exit code is stopped"; materializing a default here would
			// silently turn an ordinary probe into a three-way probe and route its
			// real exit codes to unknown.
			if svc.Lifecycle.Status.StoppedInterval == 0 {
				svc.Lifecycle.Status.StoppedInterval = DefaultStoppedStatusInterval
			}
		}
		for role, action := range map[string]**Action{
			"start": &svc.Lifecycle.Start,
			"stop":  &svc.Lifecycle.Stop,
			"logs":  &svc.Lifecycle.Logs,
		} {
			if *action == nil {
				continue
			}
			normalized, err := normalizeAction(cfg, svc.Dir, svc.Shell, **action, svc.environment)
			if err != nil {
				return fmt.Errorf("service %q lifecycle.%s env files: %w", name, role, err)
			}
			*action = &normalized
		}
		if svc.Lifecycle.Start != nil {
			svc.Command = svc.Lifecycle.Start.Command
		}
		for actionName, action := range svc.Actions {
			if err := checkActionShell(fmt.Sprintf("service %q", name), actionName, action); err != nil {
				return err
			}
			normalized, err := normalizeAction(cfg, svc.Dir, svc.Shell, action, svc.environment)
			if err != nil {
				return fmt.Errorf("service %q action %q env files: %w", name, actionName, err)
			}
			svc.Actions[actionName] = normalized
		}

		// Map iteration returns a copy, so store the normalized service explicitly.
		cfg.Services[name] = svc
	}
	for groupName, group := range cfg.ActionGroups {
		if group.Dir == "" {
			group.Dir = defDir
		}
		if group.Shell == "" {
			group.Shell = defShell
		}
		if group.environment == nil {
			group.environment = &environmentSpec{parent: &environmentSpec{dotenv: append([]string(nil), cfg.dotenvPaths...), values: inlineEnvironmentDefaults(cfg)}, files: resolvedEnvFiles(group.Dir, append(append([]string(nil), cfg.Defaults.EnvFiles...), group.EnvFiles...)), values: cloneStringMap(group.Env)}
		}
		groupFiles := append(append([]string(nil), cfg.Defaults.EnvFiles...), group.EnvFiles...)
		var err error
		group.Env, err = group.environment.resolve()
		if err != nil {
			return fmt.Errorf("action group %q env files: %w", groupName, err)
		}
		for _, path := range resolvedEnvFiles(group.Dir, groupFiles) {
			cfg.WatchPaths = appendUniqueString(cfg.WatchPaths, path)
		}
		for key, value := range group.Env {
			group.Env[key] = os.ExpandEnv(value)
		}
		for actionName, action := range group.Actions {
			if err := checkActionShell(fmt.Sprintf("action group %q", groupName), actionName, action); err != nil {
				return err
			}
			normalized, err := normalizeAction(cfg, group.Dir, group.Shell, action, group.environment)
			if err != nil {
				return fmt.Errorf("action group %q action %q env files: %w", groupName, actionName, err)
			}
			group.Actions[actionName] = normalized
		}
		cfg.ActionGroups[groupName] = group
	}
	return nil
}

// checkActionShell rejects a shell declared on an action that runs an argument
// vector. It runs before inheritance fills the field, so an owner's shell stays
// silently irrelevant while an explicit one is reported instead of ignored.
func checkActionShell(owner, name string, action Action) error {
	if strings.TrimSpace(action.Shell) == "" {
		return nil
	}
	if len(action.Run) == 0 && len(action.Argv) == 0 && len(action.Params) == 0 {
		return nil
	}
	return fmt.Errorf("%s action %q: field 'shell' does not apply to an action that declares 'run', 'argv', or 'params': such an action runs without a shell", owner, name)
}

func normalizeAction(cfg *Config, ownerDir, ownerShell string, action Action, ownerEnvironment *environmentSpec) (Action, error) {
	if action.Dir == "" {
		action.Dir = ownerDir
	}
	if action.Shell == "" {
		action.Shell = ownerShell
	}
	if action.environment == nil {
		action.environment = &environmentSpec{parent: ownerEnvironment, files: resolvedEnvFiles(action.Dir, action.EnvFiles), values: cloneStringMap(action.Env)}
	} else {
		copy := *action.environment
		copy.parent = ownerEnvironment
		action.environment = &copy
	}
	var err error
	action.Env, err = action.environment.resolve()
	if err != nil {
		return Action{}, err
	}
	for _, path := range resolvedEnvFiles(action.Dir, action.EnvFiles) {
		cfg.WatchPaths = appendUniqueString(cfg.WatchPaths, path)
	}
	for key, value := range action.Env {
		action.Env[key] = os.ExpandEnv(value)
	}
	return action, nil
}

func resolvedEnvFiles(baseDir string, files []string) []string {
	resolved := append([]string(nil), files...)
	for index, path := range resolved {
		if !filepath.IsAbs(path) {
			resolved[index] = filepath.Clean(filepath.Join(baseDir, path))
		}
	}
	return resolved
}

// ServiceEnvFiles returns the env file paths a service actually reads, resolved
// the way the loader resolves them: relative to the service's directory, with
// the project defaults prepended. Preflight checks outside this package need
// the same answer the runtime uses, not a second guess at the base directory.
func ServiceEnvFiles(cfg *Config, svc Service) []string { return resolvedServiceEnvFiles(cfg, svc) }

func resolvedServiceEnvFiles(cfg *Config, svc Service) []string {
	files := append(append([]string(nil), cfg.Defaults.EnvFiles...), svc.EnvFiles...)
	for index, path := range files {
		if filepath.IsAbs(path) {
			continue
		}
		base := svc.Dir
		if base == "" {
			base = cfg.Defaults.Dir
		}
		files[index] = filepath.Clean(filepath.Join(base, path))
	}
	return files
}

func readDotEnv(path string) (map[string]string, error) {
	values := make(map[string]string)
	file, err := os.Open(path)
	if os.IsNotExist(err) {
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close() //nolint:errcheck // read-only handle, so Close cannot report a lost write.
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, value, found := strings.Cut(line, "=")
		if !found || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("invalid entry %q", line)
		}
		value = strings.TrimSpace(value)
		if unquoted, unquoteErr := strconv.Unquote(value); unquoteErr == nil {
			value = unquoted
		}
		values[strings.TrimSpace(key)] = value
	}
	return values, scanner.Err()
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func appendUniqueString(values []string, value string) []string {
	if containsString(values, value) {
		return values
	}
	return append(values, value)
}

// applyCheckDefaults fills probe timing values that were not configured.
func applyCheckDefaults(c *CheckConfig) {
	if c == nil {
		return
	}
	if c.Interval == 0 {
		c.Interval = DefaultCheckInterval
	}
	if c.Timeout == 0 {
		c.Timeout = DefaultCheckTimeout
	}
	if c.FailureThreshold == 0 {
		c.FailureThreshold = DefaultCheckFailureThreshold
	}
}

// ServiceNames returns service names in declaration order.
func (cfg *Config) ServiceNames() []string {
	return orderedNames(cfg.ServiceOrder, cfg.Services)
}

// orderedNames lists the keys of values in declaration order. The order is a
// hint recorded while parsing, never the source of truth: entries missing from
// values are skipped, and keys the order does not mention, which happens when a
// source format cannot express ordering, follow alphabetically so the result
// stays deterministic either way.
func orderedNames[V any](order []string, values map[string]V) []string {
	names := make([]string, 0, len(values))
	listed := make(map[string]struct{}, len(values))
	for _, name := range order {
		if _, exists := values[name]; !exists {
			continue
		}
		if _, duplicate := listed[name]; duplicate {
			continue
		}
		listed[name] = struct{}{}
		names = append(names, name)
	}
	remainder := make([]string, 0, len(values)-len(names))
	for name := range values {
		if _, ordered := listed[name]; !ordered {
			remainder = append(remainder, name)
		}
	}
	sort.Strings(remainder)
	return append(names, remainder...)
}

// GetAllTags returns every unique service tag.
func (cfg *Config) GetAllTags() []string {
	tagSet := make(map[string]struct{})
	for _, svc := range cfg.Services {
		for _, tag := range svc.Tags {
			tagSet[tag] = struct{}{}
		}
	}
	tags := make([]string, 0, len(tagSet))
	for tag := range tagSet {
		tags = append(tags, tag)
	}
	return tags
}

// GetServicesByTags returns services matching at least one requested tag.
func (cfg *Config) GetServicesByTags(tags []string) []string {
	tagSet := make(map[string]struct{}, len(tags))
	for _, t := range tags {
		tagSet[strings.ToLower(t)] = struct{}{}
	}

	var names []string
	for name, svc := range cfg.Services {
		for _, t := range svc.Tags {
			if _, ok := tagSet[strings.ToLower(t)]; ok {
				names = append(names, name)
				break
			}
		}
	}
	return names
}

// GetDependsOn returns the direct dependency adjacency list.
func (cfg *Config) GetDependsOn() map[string][]string {
	deps := make(map[string][]string)
	for name, svc := range cfg.Services {
		deps[name] = svc.DependsOn
	}
	return deps
}
