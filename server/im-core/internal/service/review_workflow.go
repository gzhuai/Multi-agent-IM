package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// ErrReviewWorkflowNotFound 表示评审工作流不存在。
var ErrReviewWorkflowNotFound = errors.New("review workflow not found")

const reviewSystemSenderID = "00000000-0000-4000-8000-000000000000"

// ReviewWorkflowStore 是评审工作流所需的持久化接口（*repository.PostgresStore 实现）。
type ReviewWorkflowStore interface {
	GetDocument(ctx context.Context, id string) (*domain.ChannelDocument, error)
	UpdateDocument(ctx context.Context, doc *domain.ChannelDocument) error
	NextDocumentVersion(ctx context.Context, docID string) (int, error)
	CreateDocumentVersion(ctx context.Context, v *domain.DocumentVersion) error
	GetEmployee(ctx context.Context, id string) (*domain.Employee, error)
	CreateReviewWorkflow(ctx context.Context, wf *domain.ReviewWorkflow) error
	GetReviewWorkflow(ctx context.Context, id string) (*domain.ReviewWorkflow, error)
	FindActiveReviewWorkflow(ctx context.Context, channelID string) (*domain.ReviewWorkflow, error)
	ListReviewWorkflows(ctx context.Context, channelID string) ([]domain.ReviewWorkflow, error)
	UpdateReviewWorkflow(ctx context.Context, wf *domain.ReviewWorkflow) error
	CreateDocumentReview(ctx context.Context, rv *domain.DocumentReview) error
	ListDocumentReviews(ctx context.Context, workflowID string) ([]domain.DocumentReview, error)
}

// ReviewTaskSender 把评审/修订任务送达指定员工（*V3Dispatcher 实现）。
type ReviewTaskSender interface {
	SendReviewTask(ctx context.Context, channelID string, emp *domain.Employee, prompt string, material map[string]any) error
}

// StartReviewRequest 是 POST /api/reviews 的请求。
type StartReviewRequest struct {
	ChannelID  string `json:"channel_id"`
	DocumentID string `json:"document_id"`
	AuthorID   string `json:"author_id"`
	ReviewerID string `json:"reviewer_id"`
	MaxRounds  int    `json:"max_rounds"`
	CreatedBy  string `json:"created_by"`
}

// ReviewWorkflowService 实现「方案评审」固定工作流：
//
//	评审官读冻结版本 → VERDICT: PASS/REVISE → 必改则转作者修改 → 新版本复审 → 通过/达到轮次上限升级人类
type ReviewWorkflowService struct {
	store  ReviewWorkflowStore
	sender ReviewTaskSender
	sink   MessageSink
	now    func() time.Time
}

func NewReviewWorkflowService(store ReviewWorkflowStore, sender ReviewTaskSender, sink MessageSink) *ReviewWorkflowService {
	return &ReviewWorkflowService{store: store, sender: sender, sink: sink, now: time.Now}
}

// StartReview 启动一轮方案评审：冻结当前文档版本为基线，派评审官评审。
func (s *ReviewWorkflowService) StartReview(ctx context.Context, req StartReviewRequest) (*domain.ReviewWorkflow, error) {
	channelID := strings.TrimSpace(req.ChannelID)
	documentID := strings.TrimSpace(req.DocumentID)
	authorID := strings.TrimSpace(req.AuthorID)
	reviewerID := strings.TrimSpace(req.ReviewerID)
	if channelID == "" || documentID == "" || authorID == "" || reviewerID == "" {
		return nil, fmt.Errorf("%w: channel_id, document_id, author_id, reviewer_id are required", ErrInvalidArgument)
	}
	if authorID == reviewerID {
		return nil, fmt.Errorf("%w: author and reviewer must be different employees", ErrInvalidArgument)
	}
	maxRounds := req.MaxRounds
	if maxRounds <= 0 {
		maxRounds = 2
	}
	if maxRounds > 5 {
		maxRounds = 5
	}

	doc, err := s.store.GetDocument(ctx, documentID)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, ErrDocumentNotFound
	}
	if doc.ChannelID != channelID {
		return nil, fmt.Errorf("%w: document does not belong to channel", ErrInvalidArgument)
	}
	author, err := s.store.GetEmployee(ctx, authorID)
	if err != nil {
		return nil, err
	}
	if author == nil {
		return nil, fmt.Errorf("%w: author not found", ErrInvalidArgument)
	}
	reviewer, err := s.store.GetEmployee(ctx, reviewerID)
	if err != nil {
		return nil, err
	}
	if reviewer == nil {
		return nil, fmt.Errorf("%w: reviewer not found", ErrInvalidArgument)
	}

	version, err := s.store.NextDocumentVersion(ctx, documentID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	base := &domain.DocumentVersion{
		DocumentID: documentID,
		Version:    version,
		Content:    doc.Content,
		SizeBytes:  len(doc.Content),
		CreatedBy:  req.CreatedBy,
		Note:       "评审基线",
		CreatedAt:  now,
	}
	if err := s.store.CreateDocumentVersion(ctx, base); err != nil {
		return nil, err
	}

	wf := &domain.ReviewWorkflow{
		ChannelID:      channelID,
		DocumentID:     documentID,
		DocumentName:   doc.Name,
		AuthorID:       author.ID,
		ReviewerID:     reviewer.ID,
		Status:         "reviewing",
		Round:          1,
		MaxRounds:      maxRounds,
		CurrentVersion: version,
		CreatedBy:      req.CreatedBy,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := s.store.CreateReviewWorkflow(ctx, wf); err != nil {
		return nil, err
	}
	s.broadcastSystem(channelID, fmt.Sprintf(
		"📋 评审工作流启动：文档《%s》v%d · 作者 %s · 评审官 %s（最多 %d 轮）",
		doc.Name, version, author.Name, reviewer.Name, maxRounds,
	))

	prompt := buildReviewPrompt(doc.Name, version, 1, maxRounds, "")
	material := map[string]any{
		"kind":             "review",
		"document_name":    doc.Name,
		"version":          version,
		"document_content": doc.Content,
		"round":            1,
		"max_rounds":       maxRounds,
		"auto_approve":     true,
	}
	s.dispatchTask(wf, reviewer, prompt, material)
	return wf, nil
}

// List 列出频道的评审工作流。
func (s *ReviewWorkflowService) List(ctx context.Context, channelID string) ([]domain.ReviewWorkflow, error) {
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, fmt.Errorf("%w: channel_id is required", ErrInvalidArgument)
	}
	list, err := s.store.ListReviewWorkflows(ctx, channelID)
	if list == nil {
		list = []domain.ReviewWorkflow{}
	}
	return list, err
}

// Get 查询单个工作流（含评审记录）。
func (s *ReviewWorkflowService) Get(ctx context.Context, id string) (*domain.ReviewWorkflow, error) {
	wf, err := s.store.GetReviewWorkflow(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if wf == nil {
		return nil, ErrReviewWorkflowNotFound
	}
	reviews, err := s.store.ListDocumentReviews(ctx, wf.ID)
	if err != nil {
		return nil, err
	}
	wf.Reviews = reviews
	return wf, nil
}

// HandleAgentReply 处理员工回复。若该回复属于当前活跃评审工作流（评审官/作者），返回 true 表示已消费。
func (s *ReviewWorkflowService) HandleAgentReply(ctx context.Context, msg *domain.Message) bool {
	if msg == nil || msg.SenderType != "agent" {
		return false
	}
	wf, err := s.store.FindActiveReviewWorkflow(ctx, msg.ChannelID)
	if err != nil || wf == nil {
		return false
	}
	switch wf.Status {
	case "reviewing":
		if msg.SenderID != wf.ReviewerID {
			return false
		}
		s.handleReviewReply(ctx, wf, msg)
		return true
	case "revising":
		if msg.SenderID != wf.AuthorID {
			return false
		}
		s.handleAuthorReply(ctx, wf, msg)
		return true
	}
	return false
}

func (s *ReviewWorkflowService) handleReviewReply(ctx context.Context, wf *domain.ReviewWorkflow, msg *domain.Message) {
	verdict, mustFix := ParseReviewVerdict(msg.Content)
	if mustFix == nil {
		mustFix = []string{}
	}
	rv := &domain.DocumentReview{
		WorkflowID: wf.ID,
		DocumentID: wf.DocumentID,
		Version:    wf.CurrentVersion,
		ReviewerID: wf.ReviewerID,
		Verdict:    verdict,
		MustFix:    mustFix,
		Body:       msg.Content,
		CreatedAt:  s.now(),
	}
	_ = s.store.CreateDocumentReview(ctx, rv)

	switch verdict {
	case "pass":
		wf.Status = "passed"
		_ = s.store.UpdateReviewWorkflow(ctx, wf)
		s.broadcastSystem(wf.ChannelID, fmt.Sprintf(
			"✅ 评审通过：文档《%s》v%d（第 %d/%d 轮）· 评审官 %s",
			wf.DocumentName, wf.CurrentVersion, wf.Round, wf.MaxRounds, s.employeeName(ctx, wf.ReviewerID),
		))
	case "revise":
		if wf.Round >= wf.MaxRounds {
			wf.Status = "escalated"
			_ = s.store.UpdateReviewWorkflow(ctx, wf)
			s.broadcastSystem(wf.ChannelID, fmt.Sprintf(
				"⚠️ 评审未通过且已达最大轮次（%d/%d）：文档《%s》v%d 有 %d 条必改项，请人类决定是否继续",
				wf.Round, wf.MaxRounds, wf.DocumentName, wf.CurrentVersion, len(mustFix),
			))
			return
		}
		wf.Status = "revising"
		_ = s.store.UpdateReviewWorkflow(ctx, wf)
		authorName := s.employeeName(ctx, wf.AuthorID)
		s.broadcastSystem(wf.ChannelID, fmt.Sprintf(
			"📝 评审官提出 %d 条必改项，已转给作者 %s 修改（第 %d/%d 轮）",
			len(mustFix), authorName, wf.Round, wf.MaxRounds,
		))
		author, err := s.store.GetEmployee(ctx, wf.AuthorID)
		if err != nil || author == nil {
			s.escalate(ctx, wf, "作者员工不存在，无法派发修订任务")
			return
		}
		doc, _ := s.store.GetDocument(ctx, wf.DocumentID)
		content := ""
		if doc != nil {
			content = doc.Content
		}
		prompt := buildRevisionPrompt(wf.DocumentName, wf.CurrentVersion, wf.Round, wf.MaxRounds, msg.Content)
		material := map[string]any{
			"kind":             "revision",
			"document_name":    wf.DocumentName,
			"version":          wf.CurrentVersion,
			"document_content": content,
			"previous_review":  msg.Content,
			"round":            wf.Round,
			"max_rounds":       wf.MaxRounds,
			"auto_approve":     true,
		}
		s.dispatchTask(wf, author, prompt, material)
	default:
		s.escalate(ctx, wf, "评审回复未能解析出 VERDICT: PASS / VERDICT: REVISE，已升级给人类确认")
	}
}

func (s *ReviewWorkflowService) handleAuthorReply(ctx context.Context, wf *domain.ReviewWorkflow, msg *domain.Message) {
	content := ExtractMarkdownDocument(msg.Content)
	doc, err := s.store.GetDocument(ctx, wf.DocumentID)
	if err != nil || doc == nil {
		s.escalate(ctx, wf, "文档不存在，无法保存修订")
		return
	}
	if strings.TrimSpace(content) == "" {
		s.escalate(ctx, wf, "作者回复为空，无法保存修订")
		return
	}
	newVersion, err := s.store.NextDocumentVersion(ctx, wf.DocumentID)
	if err != nil {
		s.escalate(ctx, wf, fmt.Sprintf("计算新版本失败：%v", err))
		return
	}
	now := s.now()
	doc.Content = content
	doc.SizeBytes = len(content)
	doc.UpdatedAt = now
	if err := s.store.UpdateDocument(ctx, doc); err != nil {
		s.escalate(ctx, wf, fmt.Sprintf("保存修订失败：%v", err))
		return
	}
	_ = s.store.CreateDocumentVersion(ctx, &domain.DocumentVersion{
		DocumentID: wf.DocumentID,
		Version:    newVersion,
		Content:    content,
		SizeBytes:  len(content),
		CreatedBy:  wf.AuthorID,
		Note:       fmt.Sprintf("第 %d 轮修订", wf.Round),
		CreatedAt:  now,
	})
	wf.Round++
	wf.CurrentVersion = newVersion
	wf.Status = "reviewing"
	if err := s.store.UpdateReviewWorkflow(ctx, wf); err != nil {
		s.escalate(ctx, wf, fmt.Sprintf("更新工作流失败：%v", err))
		return
	}
	s.broadcastSystem(wf.ChannelID, fmt.Sprintf(
		"📄 作者已提交修订版 v%d，进入第 %d/%d 轮评审",
		newVersion, wf.Round, wf.MaxRounds,
	))
	reviewer, err := s.store.GetEmployee(ctx, wf.ReviewerID)
	if err != nil || reviewer == nil {
		s.escalate(ctx, wf, "评审官不存在，无法继续评审")
		return
	}
	prevReview := ""
	if reviews, rerr := s.store.ListDocumentReviews(ctx, wf.ID); rerr == nil && len(reviews) > 0 {
		prevReview = reviews[len(reviews)-1].Body
	}
	prompt := buildReviewPrompt(wf.DocumentName, newVersion, wf.Round, wf.MaxRounds, prevReview)
	material := map[string]any{
		"kind":             "review",
		"document_name":    wf.DocumentName,
		"version":          newVersion,
		"document_content": content,
		"previous_review":  prevReview,
		"round":            wf.Round,
		"max_rounds":       wf.MaxRounds,
		"auto_approve":     true,
	}
	s.dispatchTask(wf, reviewer, prompt, material)
}

// dispatchTask 异步把任务派发给员工（Adapter Host 的 send 会阻塞到员工执行完成，
// 不能占用 API / ingest 调用链；失败则把仍处于活跃状态的工作流升级给人类）。
func (s *ReviewWorkflowService) dispatchTask(wf *domain.ReviewWorkflow, emp *domain.Employee, prompt string, material map[string]any) {
	if s.sender == nil || emp == nil {
		s.escalate(context.Background(), wf, "任务派发器或员工缺失")
		return
	}
	wfID, channelID := wf.ID, wf.ChannelID
	go func() {
		if err := s.sender.SendReviewTask(context.Background(), channelID, emp, prompt, material); err != nil {
			cur, _ := s.store.GetReviewWorkflow(context.Background(), wfID)
			if cur != nil && (cur.Status == "reviewing" || cur.Status == "revising") {
				cur.Status = "escalated"
				_ = s.store.UpdateReviewWorkflow(context.Background(), cur)
				s.broadcastSystem(channelID, "⚠️ 评审工作流已升级给人类：任务派发失败："+err.Error())
			}
		}
	}()
}

func (s *ReviewWorkflowService) escalate(ctx context.Context, wf *domain.ReviewWorkflow, reason string) {
	wf.Status = "escalated"
	_ = s.store.UpdateReviewWorkflow(ctx, wf)
	s.broadcastSystem(wf.ChannelID, "⚠️ 评审工作流已升级给人类："+reason)
}

func (s *ReviewWorkflowService) employeeName(ctx context.Context, id string) string {
	if emp, err := s.store.GetEmployee(ctx, id); err == nil && emp != nil && emp.Name != "" {
		return emp.Name
	}
	return id
}

func (s *ReviewWorkflowService) broadcastSystem(channelID, text string) {
	if s.sink == nil || strings.TrimSpace(text) == "" {
		return
	}
	s.sink.BroadcastMessage(&domain.Message{
		ID:         uuid.NewString(),
		ChannelID:  channelID,
		SenderID:   reviewSystemSenderID,
		SenderType: "system",
		SenderName: "系统",
		Content:    text,
		Meta:       &domain.MessageMeta{Chips: []domain.MessageChip{{Type: "workflow", Text: "评审工作流"}}},
		CreatedAt:  s.now(),
	})
}

// ── 解析与提示词 ───────────────────────────────────────────────────────────────

var (
	verdictRe    = regexp.MustCompile(`(?im)^\s*VERDICT\s*[:：]\s*(PASS|REVISE)\b`)
	headingRe    = regexp.MustCompile(`^#{1,6}\s*`)
	mustFixHead  = regexp.MustCompile(`^(?:#{1,6}\s*)?必改项`)
	bulletRe     = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.、)])\s*(.+)$`)
	fenceBlockRe = regexp.MustCompile("(?s)```(?:markdown|md)?\\s*\\n(.*?)\\n```")
)

// ParseReviewVerdict 解析评审官回复的结论和必改项。
func ParseReviewVerdict(text string) (verdict string, mustFix []string) {
	if m := verdictRe.FindStringSubmatch(text); len(m) == 2 {
		verdict = strings.ToLower(m[1])
	} else {
		// 容忍行内出现：VERDICT: REVISE
		inline := regexp.MustCompile(`(?i)VERDICT\s*[:：]\s*(PASS|REVISE)\b`)
		if m := inline.FindStringSubmatch(text); len(m) == 2 {
			verdict = strings.ToLower(m[1])
		} else {
			verdict = "unknown"
		}
	}
	mustFix = []string{}
	inSection := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if headingRe.MatchString(trimmed) {
			if mustFixHead.MatchString(headingRe.ReplaceAllString(trimmed, "")) {
				inSection = true
				continue
			}
			if inSection {
				break
			}
		}
		if !inSection {
			continue
		}
		if m := bulletRe.FindStringSubmatch(line); len(m) == 2 {
			item := strings.TrimSpace(m[1])
			if item != "" && item != "无" && !strings.HasPrefix(item, "无必改") && len(mustFix) < 20 {
				mustFix = append(mustFix, item)
			}
		}
	}
	// 容忍评审官漏写 VERDICT 行：有必改项即视为 REVISE
	if verdict == "unknown" && len(mustFix) > 0 {
		verdict = "revise"
	}
	return verdict, mustFix
}

// ExtractMarkdownDocument 从作者回复中提取完整 Markdown 正文（剥掉代码围栏/客套前后缀）。
func ExtractMarkdownDocument(text string) string {
	t := strings.TrimSpace(text)
	if m := fenceBlockRe.FindStringSubmatch(t); len(m) == 2 {
		return strings.TrimSpace(m[1]) + "\n"
	}
	// 去掉单一 ``` 包裹
	if strings.HasPrefix(t, "```") {
		lines := strings.Split(t, "\n")
		if len(lines) >= 2 {
			lines = lines[1:]
			if n := len(lines); n > 0 && strings.TrimSpace(lines[n-1]) == "```" {
				lines = lines[:n-1]
			}
			if body := strings.TrimSpace(strings.Join(lines, "\n")); body != "" {
				return body + "\n"
			}
		}
	}
	return t + "\n"
}

func buildReviewPrompt(docName string, version, round, maxRounds int, previousReview string) string {
	var b strings.Builder
	b.WriteString("你是本项目的独立评审官（不是作者）。请对文档《")
	b.WriteString(docName)
	b.WriteString(fmt.Sprintf("》（v%d，第 %d/%d 轮评审）做一轮严格评审。\n", version, round, maxRounds))
	b.WriteString("目标：压力测试它——指出它在哪一步会失效、哪些结论缺证据、哪些检查能被轻松绕过；不要重写方法论。\n")
	b.WriteString("完整文档内容在 context.review.document_content 中。\n")
	if previousReview != "" {
		b.WriteString("上一轮评审意见在 context.review.previous_review 中；请核查作者是否已全部落实必改项。\n")
	}
	b.WriteString("\n必须严格按以下格式输出：\n")
	b.WriteString("第一行：`VERDICT: PASS` 或 `VERDICT: REVISE`（存在必改项必须 REVISE）\n")
	b.WriteString("## 一票结论\n")
	b.WriteString("## 必改项\n（用编号列表逐条列出；没有则写「无」）\n")
	b.WriteString("## 逐条评审 / 回答\n")
	b.WriteString("## 证据不足却当结论的地方\n")
	b.WriteString("\n只做评审，不要替作者重写全文。\n")
	return b.String()
}

func buildRevisionPrompt(docName string, version, round, maxRounds int, reviewBody string) string {
	var b strings.Builder
	b.WriteString("你是作者。请根据评审意见修订文档《")
	b.WriteString(docName)
	b.WriteString(fmt.Sprintf("》（当前 v%d，第 %d/%d 轮）。\n", version, round, maxRounds))
	b.WriteString("文档全文和评审意见在 context.review 中。\n")
	b.WriteString("要求：逐条落实「必改项」中的修改；保留未涉及的内容；不要删减原有有效内容。\n")
	b.WriteString("输出格式：只输出修改后的完整 Markdown 文档正文（不要解释、不要前后客套话）。\n")
	if len(reviewBody) > 0 {
		b.WriteString("\n评审意见摘要如下（完整版见 context.review.previous_review）：\n")
		if len(reviewBody) > 600 {
			b.WriteString(reviewBody[:600] + "…")
		} else {
			b.WriteString(reviewBody)
		}
	}
	return b.String()
}
