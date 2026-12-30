package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/multi-agent-im/im-core/internal/config"
	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/multi-agent-im/im-core/internal/handler"
	"github.com/multi-agent-im/im-core/internal/repository"
	"github.com/multi-agent-im/im-core/internal/service"
)

// agentFollowupChain 先让评审工作流消费员工回复（评审官/作者），未命中再走普通 Agent 互 @ 接力。
type agentFollowupChain struct {
	workflow   *service.ReviewWorkflowService
	dispatcher *service.V3Dispatcher
}

func (c agentFollowupChain) DispatchAgentMessage(ctx context.Context, msg *domain.Message) {
	if c.dispatcher != nil {
		c.dispatcher.OnAgentMessage(ctx, msg) // 平台级观察（如群主结项汇报 → 自动关闭督促）
	}
	if c.workflow != nil && c.workflow.HandleAgentReply(ctx, msg) {
		return
	}
	if c.dispatcher != nil {
		c.dispatcher.DispatchAgentMessage(ctx, msg)
	}
}

// asyncWrapUp 把结项汇报请求异步下发：群主整轮执行可能要数十秒，HTTP 请求立即返回。
type asyncWrapUp struct{ dispatcher *service.V3Dispatcher }

func (a asyncWrapUp) DispatchWrapUp(_ context.Context, channelID string) error {
	go func() {
		if err := a.dispatcher.DispatchWrapUp(context.Background(), channelID); err != nil {
			log.Printf("[wrapup] dispatch failed for channel=%s: %v", channelID, err)
		}
	}()
	return nil
}

func main() {
	cfg := config.Load()

	log.Printf("Starting IM Core on %s:%d", cfg.Server.Host, cfg.Server.Port)

	ctx := context.Background()

	// PostgreSQL
	pgStore, err := repository.NewPostgresStore(ctx, cfg.DSN())
	if err != nil {
		log.Printf("WARN: PostgreSQL not available: %v", err)
	} else {
		defer pgStore.Close()
		log.Println("PostgreSQL connected")
	}

	// Redis
	redisAddr := fmt.Sprintf("%s:%d", cfg.Redis.Host, cfg.Redis.Port)
	redisStore, err := repository.NewRedisStore(ctx, redisAddr, cfg.Redis.Password, cfg.Redis.DB)
	if err != nil {
		log.Printf("WARN: Redis not available: %v", err)
	} else {
		defer redisStore.Close()
		log.Println("Redis connected")
	}

	// Services
	msgService := service.NewMessageService(pgStore, redisStore)
	agentClient := service.NewAgentClient("http://localhost:50051")
	auditSvc := service.NewAuditService(pgStore)
	// Adapter Host 地址（agent-runtime）：安置 provision + 消息下发
	adapterHostURL := os.Getenv("ADAPTER_HOST_URL")
	if adapterHostURL == "" {
		adapterHostURL = "http://localhost:50051"
	}
	adapterSender := service.NewHTTPAdapterSender(adapterHostURL)

	// v3: 员工 / 安置 / 会话设置（P1）
	employeeSvc := service.NewEmployeeService(pgStore, msgService, adapterSender)
	conversationV3Svc := service.NewConversationV3Service(pgStore)
	configSvc := service.NewConfigService(pgStore)

	// WebSocket Hub (with message persistence)
	hub := handler.NewHub(func(msg *domain.Message) error {
		return msgService.PersistMessage(context.Background(), msg)
	})

	// v3: Adapter Host 调度接线（人类消息 → 路由内核 → Adapter Host；员工回复经 /api/messages/ingest 回来接力）
	v3Dispatcher := service.NewV3Dispatcher(pgStore, adapterSender, hub, hub)

	// v3.1: 评审工作流（方案评审固定工作流：评审官 → 作者修订 → 复审 → 通过/升级人类）
	reviewSvc := service.NewReviewWorkflowService(pgStore, v3Dispatcher, hub)

	// v3: 督促定时器（真实下发：群主经 Adapter Host 收到督促信封）
	// 下发要等群主整轮执行完（OpenClaw/Hermes 可能数分钟），异步执行，避免 Tick 被单个频道卡住。
	nudgeScheduler := service.NewNudgeScheduler(pgStore, service.NudgeDispatcherFunc(
		func(_ context.Context, channelID, ownerID string, checks int) error {
			go func() {
				if err := v3Dispatcher.DispatchNudge(context.Background(), channelID, ownerID, checks); err != nil {
					log.Printf("[nudge] dispatch failed for channel=%s: %v", channelID, err)
				}
			}()
			return nil
		}))

	// Channel message handler: v3 路由（@谁触发谁 / 未 @ 群主兜底 / 私聊直连）。
	// 旧的「一条消息触发全频道所有 Agent」逻辑已被 v3 路由取代。
	hub.SetChannelMessageHandler(func(msg *domain.Message) {
		plan := v3Dispatcher.DispatchHumanMessage(context.Background(), msg)
		if plan.RouteText != "" {
			log.Printf("v3 route (%s): %s", msg.ChannelID, plan.RouteText)
		}
	})

	go hub.Run()

	// v3: 督促定时器（只在数据库可用时启动，避免每秒刷错误日志）
	if pgStore != nil {
		nudgeScheduler.Start(ctx)
	}
	// v3: Agent 事件桥（Redis events:agent → WebSocket agent_event）
	if redisStore != nil {
		var statusUpdater service.AgentStatusUpdater
		if pgStore != nil {
			statusUpdater = pgStore
		}
		eventBridge := service.NewEventBridge(redisStore, hub, statusUpdater)
		go eventBridge.Run(ctx)
	}

	// v2 的自主唤醒管理器（每 3 分钟唤醒空闲 Agent）已被 v3 督促定时器取代，不再启动；
	// 旧 /api/agents 接口也保留但不再被周期性调用。

	wsHandler := handler.NewWSHandler(hub, msgService)
	msgHandler := handler.NewMessageHandler(wsHandler)
	channelHandler := handler.NewChannelHandler(msgService, agentClient)
	taskService := service.NewTaskService(pgStore)
	taskHandler := handler.NewTaskHandler(taskService)
	auditHandler := handler.NewAuditHandler(auditSvc)
	emergencyHandler := handler.NewEmergencyHandler(agentClient, msgService, auditSvc)
	webhookHandler := handler.NewWebhookHandler(msgService, hub)
	exportHandler := handler.NewExportHandler(msgService)
	employeeHandler := handler.NewEmployeeHandler(employeeSvc)
	conversationV3Handler := handler.NewConversationV3Handler(conversationV3Svc, nudgeScheduler, asyncWrapUp{dispatcher: v3Dispatcher})
	configHandler := handler.NewConfigHandler(configSvc)
	approvalHandler := handler.NewApprovalHandler(adapterSender)
	opsHandler := handler.NewOpsHandler(adapterSender)
	documentSvc := service.NewDocumentService(pgStore)
	documentHandler := handler.NewDocumentHandler(documentSvc)
	reviewHandler := handler.NewReviewHandler(reviewSvc)
	quickPromptSvc := service.NewQuickPromptService(pgStore)
	quickPromptHandler := handler.NewQuickPromptHandler(quickPromptSvc)
	workspaceSvc := service.NewWorkspaceService(pgStore)
	workspaceHandler := handler.NewWorkspaceHandler(workspaceSvc)

	// Routes
	mux := http.NewServeMux()
	mux.HandleFunc("/health", msgHandler.Health)
	mux.HandleFunc("/ws", wsHandler.HandleWebSocket)
	mux.HandleFunc("/api/messages", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			msgHandler.GetHistory(w, r)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	// Channel routes — register explicit paths for Go 1.22+ mux compatibility
	mux.HandleFunc("/api/channels", channelHandler.ServeHTTP)
	mux.HandleFunc("/api/channels/", channelHandler.ServeHTTP)
	mux.HandleFunc("/api/tasks", taskHandler.ServeHTTP)
	mux.HandleFunc("/api/tasks/", taskHandler.ServeHTTP)
	mux.HandleFunc("/api/audit-logs", auditHandler.ServeHTTP)
	mux.HandleFunc("/api/audit-logs/", auditHandler.ServeHTTP)
	mux.HandleFunc("/api/emergency", emergencyHandler.ServeHTTP)
	mux.HandleFunc("/api/emergency/", emergencyHandler.ServeHTTP)
	mux.HandleFunc("/api/webhooks/", webhookHandler.ServeHTTP)
	mux.HandleFunc("/api/export/", exportHandler.ServeHTTP)
	mux.HandleFunc("/api/messages/ingest", handler.NewIngestHandler(hub, agentFollowupChain{workflow: reviewSvc, dispatcher: v3Dispatcher}).ServeHTTP)
	// v3 routes: employees / placements, conversation settings, context ops, archives
	mux.HandleFunc("/api/employees", employeeHandler.ServeHTTP)
	mux.HandleFunc("/api/employees/", employeeHandler.ServeHTTP)
	mux.HandleFunc("/api/conversations/", conversationV3Handler.ServeHTTP)
	mux.HandleFunc("/api/archives/", conversationV3Handler.ServeArchiveHTTP)
	mux.HandleFunc("/api/templates", configHandler.ServeTemplates)
	mux.HandleFunc("/api/core-config", configHandler.ServeCoreConfig)
	mux.HandleFunc("/api/core-config/", configHandler.ServeCoreConfig)
	mux.HandleFunc("/api/approvals", approvalHandler.ServeHTTP)
	mux.HandleFunc("/api/approvals/", approvalHandler.ServeHTTP)
	mux.HandleFunc("/api/ops/restart-gateway", opsHandler.ServeHTTP)
	mux.HandleFunc("/api/documents", documentHandler.ServeHTTP)
	mux.HandleFunc("/api/documents/", documentHandler.ServeHTTP)
	mux.HandleFunc("/api/reviews", reviewHandler.ServeHTTP)
	mux.HandleFunc("/api/reviews/", reviewHandler.ServeHTTP)
	mux.HandleFunc("/api/quick-prompts", quickPromptHandler.ServeHTTP)
	mux.HandleFunc("/api/quick-prompts/", quickPromptHandler.ServeHTTP)
	mux.HandleFunc("/api/workspaces/", workspaceHandler.ServeHTTP)

	server := &http.Server{
		Addr:    fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port),
		Handler: mux,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("Shutting down...")
		server.Shutdown(context.Background())
	}()

	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatalf("Server error: %v", err)
	}
	log.Println("Server stopped")
}
