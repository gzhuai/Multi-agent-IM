package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/multi-agent-im/im-core/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeReviewStore struct {
	docs      map[string]*domain.ChannelDocument
	employees map[string]*domain.Employee
	versions  map[string][]domain.DocumentVersion
	workflows map[string]*domain.ReviewWorkflow
	reviews   map[string][]domain.DocumentReview
	seq       int
}

func newFakeReviewStore() *fakeReviewStore {
	return &fakeReviewStore{
		docs:      map[string]*domain.ChannelDocument{},
		employees: map[string]*domain.Employee{},
		versions:  map[string][]domain.DocumentVersion{},
		workflows: map[string]*domain.ReviewWorkflow{},
		reviews:   map[string][]domain.DocumentReview{},
	}
}

func (f *fakeReviewStore) nextID(prefix string) string {
	f.seq++
	return prefix + "-" + string(rune('0'+f.seq))
}
func (f *fakeReviewStore) GetDocument(_ context.Context, id string) (*domain.ChannelDocument, error) {
	d, ok := f.docs[id]
	if !ok {
		return nil, nil
	}
	cp := *d
	return &cp, nil
}
func (f *fakeReviewStore) UpdateDocument(_ context.Context, doc *domain.ChannelDocument) error {
	cp := *doc
	f.docs[doc.ID] = &cp
	return nil
}
func (f *fakeReviewStore) NextDocumentVersion(_ context.Context, docID string) (int, error) {
	return len(f.versions[docID]) + 1, nil
}
func (f *fakeReviewStore) CreateDocumentVersion(_ context.Context, v *domain.DocumentVersion) error {
	cp := *v
	cp.ID = f.nextID("ver")
	f.versions[v.DocumentID] = append(f.versions[v.DocumentID], cp)
	v.ID = cp.ID
	return nil
}
func (f *fakeReviewStore) GetEmployee(_ context.Context, id string) (*domain.Employee, error) {
	e, ok := f.employees[id]
	if !ok {
		return nil, nil
	}
	cp := *e
	return &cp, nil
}
func (f *fakeReviewStore) CreateReviewWorkflow(_ context.Context, wf *domain.ReviewWorkflow) error {
	cp := *wf
	cp.ID = f.nextID("wf")
	cp.CreatedAt = time.Unix(100, 0)
	cp.UpdatedAt = time.Unix(100, 0)
	f.workflows[cp.ID] = &cp
	wf.ID = cp.ID
	return nil
}
func (f *fakeReviewStore) GetReviewWorkflow(_ context.Context, id string) (*domain.ReviewWorkflow, error) {
	wf, ok := f.workflows[id]
	if !ok {
		return nil, nil
	}
	cp := *wf
	return &cp, nil
}
func (f *fakeReviewStore) FindActiveReviewWorkflow(_ context.Context, channelID string) (*domain.ReviewWorkflow, error) {
	var found *domain.ReviewWorkflow
	for _, wf := range f.workflows {
		if wf.ChannelID == channelID && (wf.Status == "reviewing" || wf.Status == "revising") {
			if found == nil || wf.CreatedAt.After(found.CreatedAt) {
				found = wf
			}
		}
	}
	if found == nil {
		return nil, nil
	}
	cp := *found
	return &cp, nil
}
func (f *fakeReviewStore) ListReviewWorkflows(_ context.Context, channelID string) ([]domain.ReviewWorkflow, error) {
	out := []domain.ReviewWorkflow{}
	for _, wf := range f.workflows {
		if wf.ChannelID == channelID {
			out = append(out, *wf)
		}
	}
	return out, nil
}
func (f *fakeReviewStore) UpdateReviewWorkflow(_ context.Context, wf *domain.ReviewWorkflow) error {
	cp := *wf
	f.workflows[wf.ID] = &cp
	return nil
}
func (f *fakeReviewStore) CreateDocumentReview(_ context.Context, rv *domain.DocumentReview) error {
	cp := *rv
	cp.ID = f.nextID("rv")
	cp.CreatedAt = time.Unix(100, 0)
	f.reviews[rv.WorkflowID] = append(f.reviews[rv.WorkflowID], cp)
	rv.ID = cp.ID
	return nil
}
func (f *fakeReviewStore) ListDocumentReviews(_ context.Context, workflowID string) ([]domain.DocumentReview, error) {
	return append([]domain.DocumentReview{}, f.reviews[workflowID]...), nil
}

type fakeTaskSender struct {
	calls []struct {
		ChannelID string
		Emp       *domain.Employee
		Prompt    string
		Material  map[string]any
	}
	err error
}

func (f *fakeTaskSender) SendReviewTask(_ context.Context, channelID string, emp *domain.Employee, prompt string, material map[string]any) error {
	f.calls = append(f.calls, struct {
		ChannelID string
		Emp       *domain.Employee
		Prompt    string
		Material  map[string]any
	}{channelID, emp, prompt, material})
	return f.err
}

type fakeReviewSink struct {
	messages []domain.Message
}

func (f *fakeReviewSink) BroadcastMessage(msg *domain.Message) {
	f.messages = append(f.messages, *msg)
}

func waitForCalls(t *testing.T, sender *fakeTaskSender, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(sender.calls) >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("expected %d sender calls, got %d", n, len(sender.calls))
}

func newWorkflowFixture() (*fakeReviewStore, *fakeTaskSender, *fakeReviewSink, *ReviewWorkflowService) {
	store := newFakeReviewStore()
	store.docs["doc-1"] = &domain.ChannelDocument{
		ID: "doc-1", ChannelID: "ch-1", Name: "方案.md", Content: "# 原方案\n内容 v1", SizeBytes: 20,
	}
	store.employees["author-1"] = &domain.Employee{ID: "author-1", Name: "作者", Platform: "openclaw", Placement: &domain.Placement{Status: "active"}}
	store.employees["reviewer-1"] = &domain.Employee{ID: "reviewer-1", Name: "评审官", Platform: "hermes", Placement: &domain.Placement{Status: "active"}}
	sender := &fakeTaskSender{}
	sink := &fakeReviewSink{}
	svc := NewReviewWorkflowService(store, sender, sink)
	svc.now = func() time.Time { return time.Unix(100, 0) }
	return store, sender, sink, svc
}

func TestReviewWorkflow_StartValidation(t *testing.T) {
	store, _, _, svc := newWorkflowFixture()
	ctx := context.Background()

	_, err := svc.StartReview(ctx, StartReviewRequest{ChannelID: "ch-1", DocumentID: "doc-1", AuthorID: "author-1", ReviewerID: "author-1"})
	require.Error(t, err, "作者与评审官必须不同")

	_, err = svc.StartReview(ctx, StartReviewRequest{ChannelID: "ch-1", DocumentID: "doc-x", AuthorID: "author-1", ReviewerID: "reviewer-1"})
	assert.ErrorIs(t, err, ErrDocumentNotFound)

	store.docs["doc-2"] = &domain.ChannelDocument{ID: "doc-2", ChannelID: "ch-other", Name: "x.md"}
	_, err = svc.StartReview(ctx, StartReviewRequest{ChannelID: "ch-1", DocumentID: "doc-2", AuthorID: "author-1", ReviewerID: "reviewer-1"})
	require.Error(t, err)
}

func TestReviewWorkflow_StartCreatesBaselineAndSendsReviewer(t *testing.T) {
	store, sender, sink, svc := newWorkflowFixture()
	ctx := context.Background()
	wf, err := svc.StartReview(ctx, StartReviewRequest{ChannelID: "ch-1", DocumentID: "doc-1", AuthorID: "author-1", ReviewerID: "reviewer-1"})
	require.NoError(t, err)
	assert.Equal(t, "reviewing", wf.Status)
	assert.Equal(t, 1, wf.Round)
	assert.Equal(t, 2, wf.MaxRounds)
	assert.Equal(t, 1, wf.CurrentVersion)
	require.Len(t, store.versions["doc-1"], 1)
	assert.Equal(t, "# 原方案\n内容 v1", store.versions["doc-1"][0].Content)
	waitForCalls(t, sender, 1)
	require.Len(t, sender.calls, 1)
	assert.Equal(t, "reviewer-1", sender.calls[0].Emp.ID)
	assert.Equal(t, "# 原方案\n内容 v1", sender.calls[0].Material["document_content"])
	assert.Equal(t, true, sender.calls[0].Material["auto_approve"])
	assert.Contains(t, sender.calls[0].Prompt, "VERDICT: PASS")
	require.Len(t, sink.messages, 1)
	assert.Contains(t, sink.messages[0].Content, "评审工作流启动")
}

func TestReviewWorkflow_ReviewPass(t *testing.T) {
	store, _, sink, svc := newWorkflowFixture()
	ctx := context.Background()
	_, err := svc.StartReview(ctx, StartReviewRequest{ChannelID: "ch-1", DocumentID: "doc-1", AuthorID: "author-1", ReviewerID: "reviewer-1"})
	require.NoError(t, err)

	msg := &domain.Message{ChannelID: "ch-1", SenderID: "reviewer-1", SenderType: "agent", Content: "VERDICT: PASS\n## 一票结论\n通过\n## 必改项\n无"}
	assert.True(t, svc.HandleAgentReply(ctx, msg))
	wfs, _ := store.ListReviewWorkflows(ctx, "ch-1")
	require.Len(t, wfs, 1)
	assert.Equal(t, "passed", wfs[0].Status)
	reviews := store.reviews[wfs[0].ID]
	require.Len(t, reviews, 1)
	assert.Equal(t, "pass", reviews[0].Verdict)
	assert.Equal(t, []string{}, reviews[0].MustFix)
	assert.Contains(t, sink.messages[len(sink.messages)-1].Content, "评审通过")
}

func TestReviewWorkflow_ReviseAuthorUpdateThenReviewerEscalates(t *testing.T) {
	store, sender, sink, svc := newWorkflowFixture()
	ctx := context.Background()
	wf, err := svc.StartReview(ctx, StartReviewRequest{ChannelID: "ch-1", DocumentID: "doc-1", AuthorID: "author-1", ReviewerID: "reviewer-1"})
	require.NoError(t, err)

	reviseMsg := &domain.Message{
		ChannelID: "ch-1", SenderID: "reviewer-1", SenderType: "agent",
		Content: "VERDICT: REVISE\n## 一票结论\n需修改\n## 必改项\n1. 补预算\n2. 加探针\n## 逐条评审\n略",
	}
	assert.True(t, svc.HandleAgentReply(ctx, reviseMsg))
	got, _ := store.GetReviewWorkflow(ctx, wf.ID)
	assert.Equal(t, "revising", got.Status)
	reviews := store.reviews[wf.ID]
	require.Len(t, reviews, 1)
	assert.Equal(t, []string{"补预算", "加探针"}, reviews[0].MustFix)
	waitForCalls(t, sender, 2)
	require.Len(t, sender.calls, 2)
	assert.Equal(t, "author-1", sender.calls[1].Emp.ID)
	assert.Equal(t, "revision", sender.calls[1].Material["kind"])
	assert.Contains(t, sender.calls[1].Material["previous_review"], "补预算")

	assert.False(t, svc.HandleAgentReply(ctx, &domain.Message{ChannelID: "ch-1", SenderID: "other", SenderType: "agent", Content: "hi"}))

	authorMsg := &domain.Message{ChannelID: "ch-1", SenderID: "author-1", SenderType: "agent", Content: "```markdown\n# 修订版\n加了预算与探针\n```"}
	assert.True(t, svc.HandleAgentReply(ctx, authorMsg))
	got, _ = store.GetReviewWorkflow(ctx, wf.ID)
	assert.Equal(t, "reviewing", got.Status)
	assert.Equal(t, 2, got.Round)
	assert.Equal(t, 2, got.CurrentVersion)
	assert.Equal(t, "# 修订版\n加了预算与探针\n", store.docs["doc-1"].Content)
	require.Len(t, store.versions["doc-1"], 2)
	waitForCalls(t, sender, 3)
	require.Len(t, sender.calls, 3)
	assert.Equal(t, "reviewer-1", sender.calls[2].Emp.ID)
	assert.Equal(t, 2, sender.calls[2].Material["version"])
	assert.Contains(t, sender.calls[2].Material["previous_review"], "补预算")

	revise2 := &domain.Message{ChannelID: "ch-1", SenderID: "reviewer-1", SenderType: "agent", Content: "VERDICT: REVISE\n## 必改项\n- 还没改好"}
	assert.True(t, svc.HandleAgentReply(ctx, revise2))
	got, _ = store.GetReviewWorkflow(ctx, wf.ID)
	assert.Equal(t, "escalated", got.Status)
	assert.Contains(t, sink.messages[len(sink.messages)-1].Content, "最大轮次")
}

func TestParseReviewVerdict(t *testing.T) {
	v, fixes := ParseReviewVerdict("VERDICT: REVISE\n\n## 一票结论\n不行\n## 必改项\n1. 第一条\n2. 第二条\n- 第三条\n## 其他\n1. 不算")
	assert.Equal(t, "revise", v)
	assert.Equal(t, []string{"第一条", "第二条", "第三条"}, fixes)

	v, fixes = ParseReviewVerdict("verdict: pass\n## 必改项\n无")
	assert.Equal(t, "pass", v)
	assert.Equal(t, []string{}, fixes)

	v, fixes = ParseReviewVerdict("## 必改项\n- 第一条\n没有结论行")
	assert.Equal(t, "revise", v, "漏写 VERDICT 但有必改项 → 视为 REVISE")
	assert.Equal(t, []string{"第一条"}, fixes)
	v, _ = ParseReviewVerdict("没有结论也没有必改项")
	assert.Equal(t, "unknown", v)

	v, _ = ParseReviewVerdict("评审结果\nVERDICT: PASS\n")
	assert.Equal(t, "pass", v)
}

func TestExtractMarkdownDocument(t *testing.T) {
	assert.Equal(t, "# A\n内容\n", ExtractMarkdownDocument("```markdown\n# A\n内容\n```"))
	assert.Equal(t, "# B\n", ExtractMarkdownDocument("```\n# B\n```"))
	assert.Equal(t, "# C\n", ExtractMarkdownDocument("# C"))
	assert.False(t, strings.HasPrefix(ExtractMarkdownDocument("  text  "), " "))
}
