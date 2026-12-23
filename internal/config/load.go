package config

import (
	"embed"
	"flag"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"windshift/internal/database"
	"windshift/internal/operatorcontrols"
)

// Load resolves explicit CLI flags before environment variables, then built-in
// defaults, and validates required values. It fatals (os.Exit(1))
// on missing required values so the rest of the app can treat every populated
// field as valid.
//
// The caller supplies the embedded frontend FS and a shutdown channel — these
// are wire-time values, not env-driven.
// last review: ser, 210426
func Load(frontend embed.FS, shutdownChan chan os.Signal) Config {
	var (
		operatorPolicyPath    = stringFlag("operator-policy", "WINDSHIFT_OPERATOR_POLICY", "", "Path to an operator-owned JSON controls file (changes require restart)")
		hostFlag              = stringFlag("host", "HOST", "", "Address to bind the HTTP(S) listener to (default: all interfaces)")
		portFlag              = stringFlag("port", "PORT", "8080", "Port to run the HTTP server on")
		portShort             = flag.String("p", "8080", "Port to run the HTTP server on (shorthand)")
		dbPath                = stringFlag("db", "DB_PATH", "windshift.db", "Database file path (SQLite)")
		postgresConn          = flag.String("postgres-connection-string", "", "PostgreSQL connection string")
		postgresConnShort     = flag.String("pg-conn", "", "PostgreSQL connection string (shorthand)")
		attachmentPath        = stringFlag("attachment-path", "ATTACHMENT_PATH", "", "Path to store attachments")
		disableCSRF           = flag.Bool("no-csrf", false, "Disable CSRF protection (development only)")
		allowLocalConnections = boolFlag("allow-local-connections", "ALLOW_LOCAL_CONNECTIONS", true, "Allow server-side HTTP clients (SCM, Jira, LLM, webhooks) to reach loopback/private IPs; set to false to block local connections")
		allowedHosts          = stringFlag("allowed-hosts", "ALLOWED_HOSTS", "", "Comma-separated allowed hostnames for CSRF")
		allowedPort           = flag.String("allowed-port", "", "Port for CORS/WebAuthn trusted origins")
		useProxy              = boolFlag("use-proxy", "USE_PROXY", false, "Enable proxy mode (trust X-Forwarded-Proto from private IPs)")
		allowInsecureHTTP     = boolFlag("allow-insecure-http", "ALLOW_INSECURE_HTTP", false, "Allow browser access via plain http on non-localhost origins — trusted LANs/testing only")
		baseURL               = stringFlag("base-url", "BASE_URL", "", "Public URL for the server")
		contextPath           = stringFlag("context-path", "WINDSHIFT_CONTEXT_PATH", "", "Public context path to serve Windshift under, e.g. /windshift")
		additionalProxies     = stringFlag("additional-proxies", "ADDITIONAL_PROXIES", "", "Additional proxy IPs or CIDR ranges to trust")
		proxyTrustMode        = stringFlag("proxy-trust-mode", "PROXY_TRUST_MODE", "", "How to trust forwarded headers: 'strict' (deployment templates; only loopback and ADDITIONAL_PROXIES) or 'legacy' (when unset; also trusts private and link-local peers)")
		enableSSH             = boolFlag("ssh", "SSH_ENABLED", false, "Enable SSH TUI server")
		enableMCP             = boolFlag("mcp", "MCP_ENABLED", false, "Enable MCP server at /mcp")
		sshPort               = stringFlag("ssh-port", "SSH_PORT", "23234", "SSH server port")
		sshHost               = stringFlag("ssh-host", "SSH_HOST", "localhost", "SSH server host")
		sshKeyPath            = flag.String("ssh-key", ".ssh/windshift_host_key", "SSH host key file path")
		maxReadConns          = intFlag("max-read-conns", "MAX_READ_CONNS", 30, "Max read connections (per pool; sum across pools × replicas must stay under Postgres max_connections)")
		postgresReplicaCount  = intFlag("postgres-replica-count", "POSTGRES_REPLICA_COUNT", 1, "Number of Windshift replicas sharing PostgreSQL for aggregate pool budgeting")
		postgresHeadroom      = intFlag("postgres-connection-headroom", "POSTGRES_CONNECTION_HEADROOM", 10, "PostgreSQL connections reserved for migrations, administration, and other clients")
		maxUserConcurrency    = intFlag("max-user-concurrency", "MAX_USER_CONCURRENCY", 16, "Max simultaneous in-flight /api requests per authenticated user (0 disables)")
		maxUserStreams        = intFlag("max-user-streams", "MAX_USER_STREAMS", 32, "Max concurrent live-update (SSE) streams per authenticated user (0 disables)")
		maxTemplateSeedItems  = intFlag("max-template-seed-items", "MAX_TEMPLATE_SEED_ITEMS", 1000, "Maximum seed items copied when creating a workspace from a template")
		maxWriteConns         = intFlag("max-write-conns", "MAX_WRITE_CONNS", 1, "Max write connections")
		dbRequestTimeout      = durationFlag("db-request-timeout", "DB_REQUEST_TIMEOUT", 12*time.Second, "Maximum database-work duration for ordinary HTTP requests")
		logLevel              = stringFlag("log-level", "LOG_LEVEL", "info", "Log level (debug, info, warn, error)")
		logFormat             = stringFlag("log-format", "LOG_FORMAT", "text", "Log format (text, json, logfmt)")
		tlsCertPath           = stringFlag("tls-cert", "TLS_CERT", "", "TLS certificate file path")
		tlsKeyPath            = stringFlag("tls-key", "TLS_KEY", "", "TLS key file path")
		disablePlugins        = boolFlag("disable-plugins", "DISABLE_PLUGINS", false, "Disable the plugin system")
		disableIPRateLimit    = boolFlag("disable-ip-rate-limit", "DISABLE_IP_RATE_LIMIT", false, "Disable IP-based rate limiting")
		h2c                   = boolFlag("h2c", "H2C_ENABLED", false, "Accept unencrypted HTTP/2 (h2c) on the plain listener, for a fronting proxy that speaks h2c")
		enableAdminFallback   = boolFlag("enable-fallback", "ENABLE_ADMIN_FALLBACK", false, "Enable admin password fallback")
		enableCodingAgent     = boolFlag("enable-coding-agent", "CODING_AGENT_ENABLED", false, "Enable the coding-agent harness")
		llmProvidersFile      = stringFlag("llm-providers", "LLM_PROVIDERS_FILE", "", "Path to custom LLM providers JSON file")
		aiPromptsDir          = stringFlag("ai-prompts-dir", "AI_PROMPTS_DIR", "", "Directory of custom AI prompt override files")
		memoryLimitMB         = flag.Int("memory-limit-mb", DefaultMemoryLimitMB, "Total Windshift process memory budget in MiB")
	)
	flag.Parse()
	operatorPolicy, policyErr := operatorcontrols.Load(*operatorPolicyPath)
	if policyErr != nil {
		slog.Error("FATAL: invalid operator policy", "error", policyErr)
		os.Exit(1)
	}

	// Track which flags were supplied explicitly so an alias, or a boolean set to
	// its default value, is distinguishable from an omitted one.
	explicitFlags := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { explicitFlags[f.Name] = true })

	// Reconcile the shorthand flags with their long forms. An explicitly supplied
	// value wins even when it equals the default, and when both aliases are
	// supplied the shorthand (-p) takes precedence.
	port := *portFlag
	if explicitFlags["p"] {
		port = *portShort
	}
	var pgConn string
	switch {
	case explicitFlags["postgres-connection-string"]:
		pgConn = *postgresConn
	case explicitFlags["pg-conn"]:
		pgConn = *postgresConnShort
	default:
		pgConn = os.Getenv("POSTGRES_CONNECTION_STRING")
		if pgConn == "" && os.Getenv("DB_TYPE") == "postgres" {
			pgConn = database.BuildPostgresConnString(postgresEnv())
		}
	}

	storageConfig, storageErr := resolveStorageConfig(*attachmentPath, storageEnv())
	if storageErr != nil {
		slog.Error("FATAL: invalid storage configuration", "error", storageErr)
		os.Exit(1)
	}

	var extraPluginDirs []string
	if envDirs := os.Getenv("PLUGIN_DIRS"); envDirs != "" {
		for _, dir := range strings.Split(envDirs, ",") {
			if dir = strings.TrimSpace(dir); dir != "" {
				extraPluginDirs = append(extraPluginDirs, dir)
			}
		}
	}

	// Auth: SSO_SECRET with SESSION_SECRET fallback. Fatal if both empty.
	sessionSecret := firstNonEmpty(os.Getenv("SSO_SECRET"), os.Getenv("SESSION_SECRET"))
	if sessionSecret == "" {
		slog.Error("FATAL: SSO_SECRET (or SESSION_SECRET) must be set for session signing and SSO credential encryption")
		os.Exit(1)
	}

	// Session IP binding: validated here so a typo fails at startup rather than
	// silently weakening (or hardening) session validation at runtime.
	rawSessionIPBinding := os.Getenv("SESSION_IP_BINDING")
	resolvedSessionIPBinding, sessionIPBindingErr := resolveSessionIPBinding(rawSessionIPBinding)
	if sessionIPBindingErr != nil {
		slog.Error("FATAL: invalid SESSION_IP_BINDING",
			"session_ip_binding", rawSessionIPBinding, "error", sessionIPBindingErr)
		os.Exit(1)
	}

	// WebAuthn: use the browser-visible BASE_URL hostname by default. This is
	// especially important in containers, where os.Hostname() is normally an
	// internal container ID that browsers can never use as a relying-party ID.
	// Explicit WEBAUTHN_RP_ID remains available for split-host deployments. Accept
	// a full http(s) URL there as a convenience, but retain only its hostname: the
	// WebAuthn protocol requires an RP ID rather than an origin.
	rpID := resolveWebAuthnRPID(os.Getenv("WEBAUTHN_RP_ID"), *baseURL, os.Hostname)
	rpName := firstNonEmpty(os.Getenv("WEBAUTHN_RP_NAME"), "Windshift")

	// Web Push (VAPID). Both keys must be set to enable push; subject defaults
	// to the BaseURL so the VAPID JWT carries a valid contact URL.
	vapidSubject := firstNonEmpty(os.Getenv("VAPID_SUBJECT"), *baseURL)

	resolvedMemoryLimitMB := *memoryLimitMB
	if raw := os.Getenv("WINDSHIFT_MEMORY_LIMIT_MB"); !explicitFlags["memory-limit-mb"] && raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil {
			slog.Error("FATAL: WINDSHIFT_MEMORY_LIMIT_MB must be an integer number of MiB", "value", raw)
			os.Exit(1)
		}
		resolvedMemoryLimitMB = parsed
	}
	if _, memoryErr := ResolveMemoryBudget(resolvedMemoryLimitMB); memoryErr != nil {
		slog.Error("FATAL: invalid memory limit", "error", memoryErr)
		os.Exit(1)
	}

	return Config{
		OperatorPolicy:    operatorPolicy,
		Host:              *hostFlag,
		Port:              port,
		BaseURL:           *baseURL,
		ContextPath:       normalizeContextPath(*contextPath),
		AllowedHosts:      *allowedHosts,
		AllowedPort:       *allowedPort,
		FormEmbedOrigins:  os.Getenv("FORM_EMBED_ORIGINS"),
		UseProxy:          *useProxy,
		UseProxyExplicit:  explicitFlags["use-proxy"] || os.Getenv("USE_PROXY") != "",
		AdditionalProxies: *additionalProxies,
		ProxyTrustMode:    firstNonEmpty(*proxyTrustMode, ProxyTrustModeLegacy),
		TLSCertPath:       *tlsCertPath,
		TLSKeyPath:        *tlsKeyPath,
		DisableCSRF:       *disableCSRF,
		AllowInsecureHTTP: *allowInsecureHTTP,

		AllowLocalConnections: *allowLocalConnections,

		DB: DBConfig{
			PostgresConn:       pgConn,
			SQLitePath:         *dbPath,
			MaxReadConns:       *maxReadConns,
			MaxWriteConns:      *maxWriteConns,
			ReplicaCount:       *postgresReplicaCount,
			ConnectionHeadroom: *postgresHeadroom,
			RequestTimeout:     *dbRequestTimeout,
		},
		SSH: SSHConfig{
			Enabled: *enableSSH,
			Host:    *sshHost,
			Port:    *sshPort,
			KeyPath: *sshKeyPath,
		},
		Auth: AuthConfig{
			SessionSecret:             sessionSecret,
			SessionValidationCacheTTL: parseDurationEnv("SESSION_VALIDATION_CACHE_TTL", 5*time.Second),
			SessionIPBinding:          resolvedSessionIPBinding,
		},
		WebAuthn: WebAuthnConfig{
			RPID:   rpID,
			RPName: rpName,
		},
		Logging: LoggingConfig{
			Level:  *logLevel,
			Format: *logFormat,
		},
		Plugins: PluginsConfig{
			Disabled:          *disablePlugins,
			Dir:               os.Getenv("PLUGIN_DIR"),
			ExtraDirs:         extraPluginDirs,
			LicensePubKey:     os.Getenv("PLUGIN_LICENSE_PUBKEY"),
			AllowPublicRoutes: parseBoolEnv("PLUGIN_PUBLIC_ROUTES"),
		},
		LLM: LLMConfig{
			Endpoint:                os.Getenv("LLM_ENDPOINT"),
			ProvidersFile:           *llmProvidersFile,
			PromptsDir:              *aiPromptsDir,
			ReleaseNotesItemLimit:   parseIntEnv("AI_RELEASE_NOTES_ITEM_LIMIT", 0),
			ReleaseNotesTokenBudget: parseIntEnv("AI_RELEASE_NOTES_TOKEN_BUDGET", 0),
		},
		CodingAgent: CodingAgentConfig{
			Enabled:  *enableCodingAgent,
			WSAPIURL: os.Getenv("CODING_AGENT_WS_API_URL"),
		},
		Notification: NotificationConfig{
			FlushInterval:   parseDurationEnv("NOTIFICATION_FLUSH_INTERVAL", 0),
			BatchSize:       parseIntEnv("NOTIFICATION_BATCH_SIZE", 0),
			SyncInterval:    parseDurationEnv("NOTIFICATION_SYNC_INTERVAL", 0),
			BatchInterval:   parseDurationEnv("WINDSHIFT_NOTIFICATION_BATCH_INTERVAL", 0),
			OutboxInterval:  parseDurationEnv("WINDSHIFT_EMAIL_OUTBOX_INTERVAL", 0),
			OutboxBatchSize: parseIntEnv("WINDSHIFT_EMAIL_OUTBOX_BATCH_SIZE", 0),
		},
		Reminders: ReminderConfig{
			Interval:  parseDurationEnv("WINDSHIFT_REMINDER_INTERVAL", 0),
			BatchSize: parseIntEnv("WINDSHIFT_REMINDER_BATCH_SIZE", 0),
		},
		Email: EmailConfig{
			PollInterval:    parseDurationEnv("WINDSHIFT_EMAIL_POLL_INTERVAL", 0),
			BatchSize:       parseIntEnv("WINDSHIFT_EMAIL_BATCH_SIZE", 0),
			PollConcurrency: parseIntEnv("WINDSHIFT_EMAIL_POLL_CONCURRENCY", 0),
		},
		OutboundTLS: OutboundTLSConfig{
			SkipVerify: parseBoolEnv("TLS_SKIP_VERIFY"),
		},
		Push: PushConfig{
			VAPIDPublicKey:  os.Getenv("VAPID_PUBLIC_KEY"),
			VAPIDPrivateKey: os.Getenv("VAPID_PRIVATE_KEY"),
			VAPIDSubject:    vapidSubject,
		},
		Jira: JiraConfig{
			CapturePayloadsDir: os.Getenv("JIRA_CAPTURE_PAYLOADS"),
			ImportMaxDuration:  parseDurationEnv("JIRA_IMPORT_MAX_DURATION", 0),
			ImportWatchers:     parseBoolEnv("JIRA_IMPORT_WATCHERS"),
			ImportConcurrency:  parseIntEnv("JIRA_IMPORT_CONCURRENCY", 0),
			AttachmentTimeout:  parseDurationEnv("JIRA_IMPORT_ATTACHMENT_TIMEOUT", 0),
		},
		Memory:  MemoryConfig{LimitMB: resolvedMemoryLimitMB},
		Storage: storageConfig,

		AttachmentPath:       *attachmentPath,
		EnableAdminFallback:  *enableAdminFallback,
		DisableIPRateLimit:   *disableIPRateLimit,
		H2CEnabled:           *h2c,
		MaxUserConcurrency:   *maxUserConcurrency,
		MaxUserStreams:       *maxUserStreams,
		MaxTemplateSeedItems: *maxTemplateSeedItems,
		MCPEnabled:           *enableMCP,
		RecoverUser:          os.Getenv("RECOVER_USER"),

		MetricsToken: os.Getenv("WINDSHIFT_METRICS_TOKEN"),

		FrontendFiles: frontend,
		ShutdownChan:  shutdownChan,
	}
}

func resolveWebAuthnRPID(explicit, baseURL string, fallbackHostname func() (string, error)) string {
	explicit = strings.TrimSpace(explicit)
	if explicit != "" {
		if hostname, ok := webAuthnRPIDHostnameFromURL(explicit); ok {
			return hostname
		}
		return explicit
	}

	if parsed, err := url.Parse(baseURL); err == nil &&
		(parsed.Scheme == "http" || parsed.Scheme == "https") &&
		parsed.Hostname() != "" {
		return parsed.Hostname()
	}

	if fallbackHostname != nil {
		if hostname, err := fallbackHostname(); err == nil {
			return hostname
		}
	}
	return ""
}

func webAuthnRPIDHostnameFromURL(value string) (string, bool) {
	lower := strings.ToLower(value)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return "", false
	}

	parsed, err := url.Parse(value)
	if err != nil || parsed.User != nil || parsed.Hostname() == "" {
		return "", false
	}
	return parsed.Hostname(), true
}

// postgresEnv reads the POSTGRES_* family for use by database.BuildPostgresConnString.
// Kept here rather than in database/ so only this package touches env directly.
func postgresEnv() database.PostgresEnv {
	return database.PostgresEnv{
		Host:     firstNonEmpty(os.Getenv("POSTGRES_HOST"), "postgres"),
		Port:     firstNonEmpty(os.Getenv("POSTGRES_PORT"), "5432"),
		User:     firstNonEmpty(os.Getenv("POSTGRES_USER"), "windshift"),
		Password: os.Getenv("POSTGRES_PASSWORD"),
		Database: firstNonEmpty(os.Getenv("POSTGRES_DB"), "windshift"),
		SSLMode:  postgresSSLMode(),
	}
}

// postgresSSLMode validates split-variable configuration against lib/pq's SSL
// modes. Direct connection strings bypass this and keep their own sslmode.
func postgresSSLMode() string {
	raw := os.Getenv("POSTGRES_SSLMODE")
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return database.DefaultPostgresSSLMode
	}
	switch mode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		return mode
	}
	slog.Error("FATAL: POSTGRES_SSLMODE must be one of disable, allow, prefer, require, verify-ca, verify-full",
		"sslmode", raw)
	os.Exit(1)
	return ""
}

// resolveSessionIPBinding validates SESSION_IP_BINDING and returns the mode to
// store in AuthConfig. It is pure — the os.Exit for an invalid value stays in
// Load — so the accepted/rejected sets are testable without a fatal path.
//
// Empty (unset, or whitespace only) resolves to DefaultSessionIPBinding rather
// than failing: the variable is optional.
func resolveSessionIPBinding(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return DefaultSessionIPBinding, nil
	}
	switch mode {
	case SessionIPBindingLog, SessionIPBindingStrict, SessionIPBindingOff:
		return mode, nil
	}
	return "", fmt.Errorf("SESSION_IP_BINDING must be one of %s, %s, %s; got %q",
		SessionIPBindingLog, SessionIPBindingStrict, SessionIPBindingOff, raw)
}

func normalizeContextPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if p == "/" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasSuffix(p, "/") {
		slog.Error("FATAL: WINDSHIFT_CONTEXT_PATH / --context-path must be a non-root absolute path without a trailing slash", "context_path", raw)
		os.Exit(1)
	}
	if strings.ContainsAny(p, "?#\\") || strings.Contains(p, "//") {
		slog.Error("FATAL: WINDSHIFT_CONTEXT_PATH / --context-path must be a clean URL path", "context_path", raw)
		os.Exit(1)
	}
	decoded, err := url.PathUnescape(p)
	if err != nil || decoded != p || strings.Contains(decoded, "..") {
		slog.Error("FATAL: WINDSHIFT_CONTEXT_PATH / --context-path must not contain encoded bytes or traversal", "context_path", raw)
		os.Exit(1)
	}
	return p
}

// StorageEnv is the raw environment input for storage resolution. Keeping it
// as a value (rather than reading os.Getenv inside the resolver) makes the
// fail-fast matrix testable.
type StorageEnv struct {
	Backend          string
	S3Endpoint       string
	S3Bucket         string
	S3Region         string
	S3AccessKeyID    string
	S3SecretKey      string
	S3ForcePathStyle bool
	S3Prefix         string
}

func storageEnv() StorageEnv {
	return StorageEnv{
		Backend:          os.Getenv("STORAGE_BACKEND"),
		S3Endpoint:       os.Getenv("S3_ENDPOINT"),
		S3Bucket:         os.Getenv("S3_BUCKET"),
		S3Region:         os.Getenv("S3_REGION"),
		S3AccessKeyID:    os.Getenv("S3_ACCESS_KEY_ID"),
		S3SecretKey:      os.Getenv("S3_SECRET_ACCESS_KEY"),
		S3ForcePathStyle: parseBoolEnv("S3_FORCE_PATH_STYLE"),
		S3Prefix:         os.Getenv("S3_PREFIX"),
	}
}

// resolveStorageConfig validates STORAGE_BACKEND and the S3_* family. Local
// disk remains the default; S3 is opt-in and must carry a bucket.
func resolveStorageConfig(localPath string, env StorageEnv) (StorageConfig, error) {
	backend := strings.ToLower(strings.TrimSpace(env.Backend))
	if backend == "" {
		backend = StorageBackendLocal
	}

	switch backend {
	case StorageBackendLocal:
		return StorageConfig{Backend: StorageBackendLocal, LocalPath: localPath}, nil

	case StorageBackendS3:
		bucket := strings.TrimSpace(env.S3Bucket)
		if bucket == "" {
			return StorageConfig{}, fmt.Errorf("STORAGE_BACKEND=s3 requires S3_BUCKET")
		}
		if (env.S3AccessKeyID == "") != (env.S3SecretKey == "") {
			return StorageConfig{}, fmt.Errorf("S3_ACCESS_KEY_ID and S3_SECRET_ACCESS_KEY must be set together (leave both unset to use the AWS credential chain)")
		}
		region := strings.TrimSpace(env.S3Region)
		if region == "" {
			region = "us-east-1"
		}
		return StorageConfig{
			Backend:   StorageBackendS3,
			LocalPath: localPath,
			S3: S3StorageConfig{
				Endpoint:        strings.TrimSpace(env.S3Endpoint),
				Bucket:          bucket,
				Region:          region,
				AccessKeyID:     env.S3AccessKeyID,
				SecretAccessKey: env.S3SecretKey,
				Prefix:          strings.Trim(strings.TrimSpace(env.S3Prefix), "/"),
				ForcePathStyle:  env.S3ForcePathStyle,
			},
		}, nil
	}

	return StorageConfig{}, fmt.Errorf(`STORAGE_BACKEND must be "local" or "s3", got %q`, env.Backend)
}
