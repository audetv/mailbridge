package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"log/slog"

	"github.com/audetv/mailbridge/internal/adapters"
	"github.com/audetv/mailbridge/internal/ai"
	"github.com/audetv/mailbridge/internal/classifier"
	"github.com/audetv/mailbridge/internal/config"
	"github.com/audetv/mailbridge/internal/extractor"
	"github.com/audetv/mailbridge/internal/health"
	"github.com/audetv/mailbridge/internal/logging"
	"github.com/audetv/mailbridge/internal/mailbox"
	"github.com/audetv/mailbridge/internal/metrics"
	"github.com/audetv/mailbridge/internal/parser"
	"github.com/audetv/mailbridge/internal/processor"
	"github.com/audetv/mailbridge/internal/sender"
	"github.com/audetv/mailbridge/internal/store"
	"github.com/audetv/mailbridge/internal/store/sqlite"
	"github.com/audetv/mailbridge/internal/version"
	"github.com/audetv/mailbridge/internal/web"
	"github.com/audetv/mailbridge/internal/worker"
)

//go:embed static
var staticFiles embed.FS

func main() {
	// Подкоманда version: печатает вшитую версию и выходит без загрузки конфига
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version.Info())
		return
	}

	fmt.Println(version.Info())

	// ---------------------------------------------------------------------------
	// Конфигурация
	// ---------------------------------------------------------------------------
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	logger := logging.New(cfg.Logging.Level, cfg.Logging.Format)
	slog.SetDefault(logger)

	logger.Info("starting mailbridge",
		"version", version.Short(),
		"commit", version.Commit,
	)

	rulesCfg, err := config.LoadRules(cfg.NLP.RulesFile)
	if err != nil {
		logger.Error("failed to load rules", "error", err)
		os.Exit(1)
	}
	logger.Info("rules loaded",
		"file", cfg.NLP.RulesFile,
		"rules_count", len(rulesCfg.Rules),
	)

	// ---------------------------------------------------------------------------
	// Контекст с graceful shutdown
	// ---------------------------------------------------------------------------
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	// ---------------------------------------------------------------------------
	// Хранилище
	// ---------------------------------------------------------------------------
	st, err := sqlite.NewStore(cfg.Storage.DSN)
	if err != nil {
		logger.Error("failed to create store", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	if err := st.Migrate(context.Background()); err != nil {
		logger.Error("failed to migrate store", "error", err)
		os.Exit(1)
	}
	logger.Info("database migrated")

	attStore, err := extractor.NewAttachmentStore(cfg.Attachments.Dir)
	if err != nil {
		logger.Error("failed to create attachment store", "error", err)
		os.Exit(1)
	}

	// ---------------------------------------------------------------------------
	// Метрики
	// ---------------------------------------------------------------------------
	m := metrics.New()

	// ---------------------------------------------------------------------------
	// NLP и классификация
	// ---------------------------------------------------------------------------
	rules := classifier.ConvertRules(rulesCfg.Rules)
	cl := classifier.NewRuleBasedClassifier(
		rules,
		rulesCfg.UrgencyPatterns,
		rulesCfg.ValidTypesMap(),
		rulesCfg.ValidPrioritiesMap(),
	)

	par := parser.NewFieldParser(
		rulesCfg.ValidTypesMap(),
		rulesCfg.ValidPrioritiesMap(),
	)

	// ---------------------------------------------------------------------------
	// Websocket
	// ---------------------------------------------------------------------------
	broker := web.NewEventBroker()

	// ---------------------------------------------------------------------------
	// Extractor и Processor
	// ---------------------------------------------------------------------------
	ext := extractor.NewExtractor(attStore)

	// ---------------------------------------------------------------------------
	// AI Client (если включён в конфиге)
	// ---------------------------------------------------------------------------
	// Системный промпт: приоритет MAILBRIDGE_AI_SYSTEM_PROMPT > MAILBRIDGE_AI_SYSTEM_FILE.
	// Файл — из Modelfile (SYSTEM-блок); выносим наружу, чтобы одна модель (qwen3.8-74k)
	// работала и у агента, и у mailbridge в памяти без выгрузок (решение §7 #16, 2026-08-30).
	var aiSystemPrompt string
	if cfg.AI.SystemPrompt != "" {
		aiSystemPrompt = cfg.AI.SystemPrompt
	} else if cfg.AI.SystemPromptFile != "" {
		data, err := os.ReadFile(cfg.AI.SystemPromptFile)
		if err != nil {
			logger.Error("failed to read AI system prompt file", "path", cfg.AI.SystemPromptFile, "error", err)
			logger.Warn("continuing without system prompt (JSON-формат может деградировать)")
		} else {
			aiSystemPrompt = string(data)
			logger.Info("AI system prompt loaded from file", "path", cfg.AI.SystemPromptFile, "chars", len(aiSystemPrompt))
		}
	}

	var aiClient ai.Client
	if cfg.AI.Enabled {
		switch cfg.AI.Provider {
		case "ollama":
			aiClient = ai.NewOllamaClient(cfg.AI.BaseURL, cfg.AI.Model)
			aiClient.(*ai.OllamaClient).SetSystem(aiSystemPrompt)
			aiClient.(*ai.OllamaClient).SetTemperature(cfg.AI.Temperature)
		case "openai":
			aiClient = ai.NewOpenAIClient(cfg.AI.BaseURL, cfg.AI.APIKey, cfg.AI.Model)
			aiClient.(*ai.OpenAIClient).SetSystem(aiSystemPrompt)
			aiClient.(*ai.OpenAIClient).SetTemperature(cfg.AI.Temperature)
			aiClient.(*ai.OpenAIClient).SetMaxTokens(cfg.AI.MaxTokens)
		}
	}

	var orchestrator *ai.Orchestrator
	if aiClient != nil {
		orchestrator = ai.NewOrchestrator(aiClient, st)
	}
	// Шаг 15: fallback-проект переопределяется через MAILBRIDGE_DEFAULT_PROJECT
	if d := os.Getenv("MAILBRIDGE_DEFAULT_PROJECT"); d != "" {
		ai.DefaultProject = d
	}

	if orchestrator != nil {
		// v0.25 шаг 7b/7d: авто-принятие AI-сроков (MAILBRIDGE_AI_AUTO_APPLY_DUE, default false).
		orchestrator.SetAutoApplyDue(cfg.AI.AutoApplyDue)
		// Фаза 3 шаг 14: проекты для AI берутся из внутренней БД (aktivные), не из Plane.
		orchestrator.SetProjectsProvider(func(ctx context.Context) ([]string, error) {
			archived := false
			projects, err := st.ListProjects(ctx, &store.ProjectFilter{Archived: &archived})
			if err != nil {
				return nil, err
			}
			names := make([]string, 0, len(projects))
			for _, p := range projects {
				if p.Name != "" {
					names = append(names, p.Name)
				}
			}
			// Fallback-проект всегда доступен для AI, даже если БД пуста.
			names = append(names, ai.DefaultProject)
			return names, nil
		})
	}

	var aiQueue *ai.Queue
	var aiWorker *ai.Worker
	if aiClient != nil {
		aiQueue = ai.NewQueue(st, 100)
		aiWorker = ai.NewWorker(aiQueue, orchestrator, st, logger, broker)

		// Загружаем pending при старте
		if err := aiQueue.LoadPending(context.Background()); err != nil {
			logger.Error("failed to load pending AI items", "error", err)
		}

		// Запускаем воркер
		go aiWorker.Start(ctx)
	}

	emailAdapter := adapters.NewEmailAdapter(ext, st, cfg.Attachments.Dir)
	proc := processor.NewMessageProcessor(
		st, cl, ext, par, cfg, logger, broker, orchestrator, cfg.AI.Enabled, emailAdapter, aiQueue,
	)

	// ---------------------------------------------------------------------------
	// Email Sender
	// ---------------------------------------------------------------------------
	emailSender := sender.NewSender(sender.Config{
		Server:   cfg.SMTP.Server,
		Port:     cfg.SMTP.Port,
		User:     cfg.SMTP.User,
		Password: cfg.SMTP.Password,
		From:     cfg.SMTP.From,
		TLS:      cfg.SMTP.TLS,
	}, logger)

	// ---------------------------------------------------------------------------
	// Mail Reader
	// ---------------------------------------------------------------------------
	mailReader := mailbox.NewReader(mailbox.Config{
		Server:   cfg.IMAP.Server,
		Port:     cfg.IMAP.Port,
		User:     cfg.IMAP.User,
		Password: cfg.IMAP.Password,
		TLS:      cfg.IMAP.TLS,
		Inbox:    cfg.IMAP.Inbox,
		Archive:  cfg.IMAP.Archive,
		Errors:   cfg.IMAP.Errors,
	}, logger)

	imapOk := false
	if err := mailReader.Connect(); err != nil {
		logger.Warn("failed to connect to IMAP, inbound mail disabled", "error", err)
	} else {
		imapOk = true
		defer func() {
			if err := mailReader.Disconnect(); err != nil {
				logger.Error("failed to disconnect IMAP", "error", err)
			}
		}()
	}

	// ---------------------------------------------------------------------------
	// Health-проверки
	// ---------------------------------------------------------------------------
	healthSrv := health.NewServer(cfg.HTTP.Listen)

	healthSrv.Register(health.NewNamedCheck("database", func(ctx context.Context) error {
		return st.Ping(ctx)
	}))

	healthSrv.Register(health.NewNamedCheck("imap", func(_ context.Context) error {
		m.SetIMAPConnected(imapOk && mailReader.IsConnected())
		if !mailReader.IsConnected() {
			return fmt.Errorf("imap not connected")
		}
		return nil
	}))

	// ---------------------------------------------------------------------------
	// HTTP-сервер (health + metrics + API)
	// ---------------------------------------------------------------------------
	mux := http.NewServeMux()

	// Раздача статики SPA
	distFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		logger.Error("failed to load static files", "error", err)
		os.Exit(1)
	}
	fileServer := http.FileServer(http.FS(distFS))

	// Отдаём index.html для маршрутов Vue Router
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// API-запросы не трогаем
		if strings.HasPrefix(r.URL.Path, "/api") {
			http.NotFound(w, r)
			return
		}

		// Проверяем существует ли файл в embed.FS
		cleanPath := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
		if cleanPath != "" && cleanPath != "." {
			if _, err := fs.Stat(distFS, cleanPath); os.IsNotExist(err) {
				r.URL.Path = "/"
			}
		}

		fileServer.ServeHTTP(w, r)
	})

	// Health
	mux.Handle("/health", healthSrv.Handler())
	mux.Handle("/ready", healthSrv.Handler())

	// Metrics
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		m.SetIMAPConnected(imapOk && mailReader.IsConnected())
		_, _ = w.Write([]byte(m.PrometheusFormat()))
	})

	// Version API (v0.27, шаг 8): публичный GET /api/version — без JWT,
	// {version, commit, built} из ldflags, значения как есть (dev/none ок).
	mux.HandleFunc("/api/version", web.Version)

	// Auth API
	authHandler := web.NewAuthHandler()
	mux.HandleFunc("/api/auth/login", authHandler.Login)
	mux.HandleFunc("/api/auth/me", authHandler.Me)

	taskHandler := web.NewTaskHandler(st, broker, "")
	// Projects API
	projectHandler := web.NewProjectHandler(st, broker)

	mux.HandleFunc("/api/projects", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			projectHandler.ListProjects(w, r)
		case http.MethodPost:
			projectHandler.CreateProject(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			projectHandler.GetProject(w, r)
		case http.MethodPut:
			projectHandler.UpdateProject(w, r)
		case http.MethodDelete:
			projectHandler.ArchiveProject(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/projects/{id}/unarchive", projectHandler.UnarchiveProject)
	mux.HandleFunc("/api/projects/{id}/tasks", projectHandler.ListProjectTasks) // Фаза 1 шаг 6: ссылка проекта на задачи

	// Epics API (модули)
	epicHandler := web.NewEpicHandler(st, broker)
	mux.HandleFunc("/api/projects/{id}/epics", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			epicHandler.ListEpicsList(w, r)
		case http.MethodPost:
			epicHandler.CreateEpicList(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/epics/{epic_id}", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			epicHandler.GetEpicDetailHandler(w, r)
		case http.MethodPut:
			epicHandler.UpdateEpicDetail(w, r)
		case http.MethodDelete:
			epicHandler.DeleteEpicDetail(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/epics/{epic_id}/tasks/{taskId}", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			epicHandler.LinkTaskEpic(w, r)
		case http.MethodDelete:
			epicHandler.UnlinkTaskEpic(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/inbox", taskHandler.ListInbox)
	mux.HandleFunc("/api/inbox/{id}", taskHandler.GetInboxItem)
	mux.HandleFunc("/api/inbox/{id}/attachments", taskHandler.GetInboxAttachments)
	mux.HandleFunc("/api/inbox/{id}/tasks", taskHandler.GetInboxItemTasks)
	mux.HandleFunc("/api/inbox/{id}/read", taskHandler.UpdateInboxStatus)
	mux.HandleFunc("/api/inbox/{id}/unread", taskHandler.UpdateInboxStatus)
	mux.HandleFunc("/api/inbox/{id}/archive", taskHandler.UpdateInboxStatus)
	mux.HandleFunc("/api/inbox/{id}/task", taskHandler.CreateTaskFromInbox)

	// Персоны (v0.24, шаг 6, Режим A). Канон: docs/ontology.md §7.7 / §7.7.1.
	personHandler := web.NewPersonHandler(st, broker)
	mux.HandleFunc("/api/persons", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			personHandler.ListPersons(w, r)
		case http.MethodPost:
			personHandler.CreatePerson(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/persons/{id}", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			personHandler.GetPerson(w, r)
		case http.MethodPut:
			personHandler.UpdatePerson(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/persons/{id}/archive", personHandler.ArchivePerson)
	mux.HandleFunc("/api/persons/{id}/unarchive", personHandler.UnarchivePerson)
	mux.HandleFunc("/api/persons/{id}/identities", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			personHandler.ListIdentities(w, r)
		case http.MethodPost:
			personHandler.AddIdentity(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	// Предложение слияния (fast-path/fuzzy): /api/persons-suggest.
	// Слияние дублей: /api/persons-merge {target_id, source_id}.
	// Отдельные пути — не /api/persons/{id}/..., чтобы не конфликтовать
	// с wildcard /api/persons/{id} в Go ServeMux (concrete vs pattern).
	mux.HandleFunc("/api/persons-suggest", personHandler.SuggestMatches)
	mux.HandleFunc("/api/persons-merge", personHandler.MergePersons)
	// Роль персоны на задаче: {requestor_id?, assignee_id?} (шаг 6, решение 6).
	mux.HandleFunc("/api/tasks/{id}/persons", personHandler.SetTaskPersonRoles)
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			taskHandler.CreateTask(w, r)
		case http.MethodPatch:
			// Bulk — пакетная смена status/project отобранных задач (v0.23, шаг 4).
			taskHandler.BulkUpdateTasks(w, r)
		default:
			taskHandler.ListTasks(w, r)
		}
	})
	mux.HandleFunc("/api/tasks/{id}/history", taskHandler.GetTaskStatusHistory)
	mux.HandleFunc("/api/tasks/{id}/attachments", taskHandler.GetTaskAttachments)
	mux.HandleFunc("/api/tasks/{id}/attachments/{attId}", taskHandler.UnlinkTaskAttachment)
	mux.HandleFunc("/api/tasks/{id}/inbox", taskHandler.GetTaskInboxItems)
	mux.HandleFunc("/api/tasks/{id}/comments/{commentId}/attachments", taskHandler.GetCommentAttachments)
	mux.HandleFunc("/api/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			taskHandler.GetTask(w, r)
		case http.MethodPatch:
			taskHandler.UpdateTask(w, r)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/api/tasks/{id}/reply", taskHandler.ReplyTask)
	// Утверждение ответа пользователю (ФАЗА 4) — только admin
	mux.HandleFunc("/api/comments/{id}/approve", taskHandler.ApproveComment)
	// Помечаем задачу прочитанной
	mux.HandleFunc("/api/tasks/{id}/mark-read", taskHandler.MarkRead)
	// Вложения
	mux.HandleFunc("/api/attachments/{path...}", taskHandler.GetAttachment)

	// WebSocket
	wsHandler := web.NewWSHandler(broker)
	mux.Handle("/api/ws", wsHandler)

	// ---------------------------------------------------------------------------
	// Воркеры
	// ---------------------------------------------------------------------------
	inboundWorker := worker.NewInboundWorker(mailReader, proc, cfg.IMAP.ScanInterval, logger)
	outboundWorker := worker.NewOutboundWorker(st, emailSender, 15*time.Second, logger)

	// ---------------------------------------------------------------------------
	// Запуск HTTP
	// ---------------------------------------------------------------------------
	httpServer := &http.Server{Addr: cfg.HTTP.Listen, Handler: mux}

	go func() {
		logger.Info("http server listening", "addr", cfg.HTTP.Listen)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("http server error", "error", err)
		}
	}()

	// ---------------------------------------------------------------------------
	// Запуск воркеров
	// ---------------------------------------------------------------------------
	go func() {
		if err := inboundWorker.Start(ctx); err != nil {
			logger.Error("inbound worker error", "error", err)
		}
	}()

	go func() {
		if err := outboundWorker.Start(ctx); err != nil {
			logger.Error("outbound worker error", "error", err)
		}
	}()

	logger.Info("mailbridge started",
		"imap_connected", imapOk,
		"imap_addr", fmt.Sprintf("%s:%d", cfg.IMAP.Server, cfg.IMAP.Port),
		"smtp_addr", fmt.Sprintf("%s:%d", cfg.SMTP.Server, cfg.SMTP.Port),
		"scan_interval", cfg.IMAP.ScanInterval,
	)

	// ---------------------------------------------------------------------------
	// Ожидание сигнала
	// ---------------------------------------------------------------------------
	sig := <-sigCh
	logger.Info("received signal, shutting down", "signal", sig)
	cancel()

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown error", "error", err)
	}

	if err := inboundWorker.Stop(shutdownCtx); err != nil {
		logger.Error("failed to stop inbound worker", "error", err)
	}
	if err := outboundWorker.Stop(shutdownCtx); err != nil {
		logger.Error("failed to stop outbound worker", "error", err)
	}

	logger.Info("mailbridge stopped")
}
