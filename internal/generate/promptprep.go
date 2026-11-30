package generate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"time"

	"pixelbench/internal/apperr"
	"pixelbench/internal/project"
)

// LocalPromptInput 只包含用户原稿与模式，不接受任何内部批准状态。
type LocalPromptInput struct {
	Prompt         string `json:"prompt"`
	NegativePrompt string `json:"negativePrompt"`
	Mode           string `json:"mode,omitempty"`
}

type PromptTextTarget struct {
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
}

type PreparedLocalPrompt struct {
	PreparedID        string           `json:"preparedId"`
	OriginalPrompt    string           `json:"originalPrompt"`
	OriginalNegative  string           `json:"originalNegative"`
	EffectivePrompt   string           `json:"effectivePrompt"`
	EffectiveNegative string           `json:"effectiveNegative"`
	Prompt            string           `json:"prompt"`
	Negative          string           `json:"negative"`
	NeedsTranslation  bool             `json:"needsTranslation"`
	Source            string           `json:"source"`
	TextTarget        PromptTextTarget `json:"textTarget"`
	ExpiresAt         string           `json:"expiresAt"`
}

// PromptSnapshot 仅在进程内比较，包含凭据的设置永不进入响应或持久化。
type PromptSnapshot struct {
	root     string
	style    project.StyleGuide
	profile  project.GenerationProfile
	settings Settings
}

func NewPromptSnapshot(root string, p project.Settings, settings Settings) PromptSnapshot {
	// 当前 Bindings 是可选指针，必须复制，防止外部修改改变冻结快照。
	if settings.Comfy.Bindings != nil {
		bindings := *settings.Comfy.Bindings
		settings.Comfy.Bindings = &bindings
	}
	return PromptSnapshot{root: root, style: p.StyleGuide, profile: p.Generation, settings: settings}
}

type preparedPromptRecord struct {
	view        PreparedLocalPrompt
	input       LocalPromptInput
	snapshot    PromptSnapshot
	expires     time.Time
	translating bool
	invalid     error
	cancel      context.CancelFunc
}

// PromptPreparer 保存至多 32 条、有效期 7 分钟的内存记录，无后台常驻任务。
// current 在翻译前后执行；消费时也必须提供最新快照。
type PromptPreparer struct {
	mu      sync.Mutex
	records map[string]*preparedPromptRecord
	now     func() time.Time
}

func NewPromptPreparer() *PromptPreparer {
	return &PromptPreparer{records: make(map[string]*preparedPromptRecord), now: time.Now}
}

func normalizeLocalInput(input LocalPromptInput) (LocalPromptInput, error) {
	input.Prompt = strings.TrimSpace(input.Prompt)
	input.NegativePrompt = strings.TrimSpace(input.NegativePrompt)
	input.Mode = strings.ToLower(strings.TrimSpace(input.Mode))
	if input.Mode == "" {
		input.Mode = JobModeGenerate
	}
	if input.Mode != JobModeGenerate && input.Mode != JobModeInpaint {
		return input, apperr.New("INVALID_MODE", "未知的生成模式")
	}
	if input.Prompt == "" {
		return input, apperr.New("INVALID_PROMPT", "请先填写提示词")
	}
	return input, nil
}

func promptTarget(settings Settings) PromptTextTarget {
	target := PromptTextTarget{Model: strings.TrimSpace(settings.OpenAI.TextModel)}
	if target.Model == "" {
		target.Model = "gpt-4o-mini"
	}
	if u, err := url.Parse(settings.TextBaseURL()); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		// 构造新 URL，避免 userinfo、query、fragment 或 opaque 数据泄露。
		target.BaseURL = (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
	}
	return target
}

func (p *PromptPreparer) Prepare(input LocalPromptInput, snapshot PromptSnapshot) (PreparedLocalPrompt, error) {
	input, err := normalizeLocalInput(input)
	if err != nil {
		return PreparedLocalPrompt{}, err
	}
	if snapshot.root == "" {
		return PreparedLocalPrompt{}, apperr.New("NO_PROJECT", "当前没有打开的项目")
	}
	req := ApplyStyle(JobRequest{Prompt: input.Prompt, NegativePrompt: input.NegativePrompt, Mode: input.Mode}, snapshot.style)
	req = decorateRequest(req, &ProfileBindings{Trigger: snapshot.profile.Trigger, Seed: snapshot.profile.Seed})
	view := PreparedLocalPrompt{OriginalPrompt: input.Prompt, OriginalNegative: input.NegativePrompt, EffectivePrompt: req.Prompt, EffectiveNegative: req.NegativePrompt, Source: "dictionary", TextTarget: promptTarget(snapshot.settings)}
	translated, err := localTranslation(req.Prompt, req.NegativePrompt)
	if err != nil {
		if !apperr.Is(err, "PROMPT_TRANSLATION_REQUIRED") {
			return PreparedLocalPrompt{}, err
		}
		view.NeedsTranslation = true
	} else {
		view.Prompt, view.Negative = translated.Prompt, translated.Negative
	}
	var id [24]byte
	if _, err := rand.Read(id[:]); err != nil {
		return PreparedLocalPrompt{}, apperr.Wrap("PROMPT_PREPARE_FAILED", "无法创建提示词准备记录", err)
	}
	view.PreparedID = hex.EncodeToString(id[:])
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	for key, record := range p.records {
		if !now.Before(record.expires) {
			p.removeLocked(key)
		}
	}
	if len(p.records) >= 32 {
		return PreparedLocalPrompt{}, apperr.New("PREPARED_PROMPT_LIMIT", "提示词准备记录过多，请取消旧记录后重试")
	}
	expires := now.Add(7 * time.Minute)
	view.ExpiresAt = expires.UTC().Format(time.RFC3339Nano)
	p.records[view.PreparedID] = &preparedPromptRecord{view: view, input: input, snapshot: snapshot, expires: expires}
	return view, nil
}

func (p *PromptPreparer) removeLocked(id string) {
	if record := p.records[id]; record != nil && record.cancel != nil {
		record.cancel()
	}
	delete(p.records, id)
}

func (p *PromptPreparer) checkedLocked(id string, snapshot PromptSnapshot) (*preparedPromptRecord, error) {
	record := p.records[id]
	if record == nil {
		return nil, apperr.New("PREPARED_PROMPT_NOT_FOUND", "准备记录不存在、已取消或已消费，请重新准备")
	}
	if !p.now().Before(record.expires) {
		p.removeLocked(id)
		return nil, apperr.New("PREPARED_PROMPT_EXPIRED", "准备记录已过期，请重新准备")
	}
	if !sameRoot(record.snapshot.root, snapshot.root) {
		p.removeLocked(id)
		return nil, apperr.New("PROJECT_CHANGED", "项目已切换，请重新准备提示词")
	}
	if record.invalid != nil {
		err := record.invalid
		p.removeLocked(id)
		return nil, err
	}
	if !reflect.DeepEqual(record.snapshot, snapshot) {
		p.removeLocked(id)
		return nil, apperr.New("PREPARED_PROMPT_CONFIG_CHANGED", "风格、生成档案或接口设置已变化，请重新准备并确认")
	}
	return record, nil
}

func (p *PromptPreparer) Translate(id string, current func() (PromptSnapshot, error)) (PreparedLocalPrompt, error) {
	p.mu.Lock()
	snapshot, err := current()
	if err != nil {
		p.removeLocked(id)
		p.mu.Unlock()
		return PreparedLocalPrompt{}, err
	}
	record, err := p.checkedLocked(id, snapshot)
	if err != nil {
		p.mu.Unlock()
		return PreparedLocalPrompt{}, err
	}
	if record.translating {
		p.mu.Unlock()
		return PreparedLocalPrompt{}, apperr.New("PREPARED_PROMPT_BUSY", "该提示词正在翻译，请勿重复调用")
	}
	if !record.view.NeedsTranslation {
		view := record.view
		p.mu.Unlock()
		return view, nil
	}
	ctx, cancel := context.WithDeadline(context.Background(), record.expires)
	record.translating, record.cancel = true, cancel
	view := record.view
	p.mu.Unlock()
	defer cancel()
	translated, translateErr := TranslatePromptContext(ctx, snapshot.settings, view.EffectivePrompt, view.EffectiveNegative)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.records[id] != record {
		return PreparedLocalPrompt{}, apperr.New("PREPARED_PROMPT_NOT_FOUND", "准备记录已取消或失效")
	}
	next, err := current()
	if err != nil {
		p.removeLocked(id)
		return PreparedLocalPrompt{}, err
	}
	if _, err = p.checkedLocked(id, next); err != nil {
		return PreparedLocalPrompt{}, err
	}
	if translateErr != nil {
		// 失败后也消除 ID，防止 UI 重试隐式造成重复费用。
		p.removeLocked(id)
		return PreparedLocalPrompt{}, translateErr
	}
	record.translating, record.cancel = false, nil
	record.view.Prompt, record.view.Negative, record.view.Source = translated.Prompt, translated.Negative, translated.Source
	record.view.NeedsTranslation = false
	return record.view, nil
}

// Consume 原子消费一次批准结果；内部标志不从 JSON 获取。
func (p *PromptPreparer) Consume(id string, req JobRequest, snapshot PromptSnapshot) (JobRequest, error) {
	input, err := normalizeLocalInput(LocalPromptInput{Prompt: req.Prompt, NegativePrompt: req.NegativePrompt, Mode: req.Mode})
	if err != nil {
		return req, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	record, err := p.checkedLocked(id, snapshot)
	if err != nil {
		return req, err
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		provider = snapshot.settings.DefaultProvider
	}
	if provider != "" && provider != ProviderComfyUI {
		return req, apperr.New("PREPARED_PROMPT_MISMATCH", "本机提示词准备记录不能用于云图像生成")
	}
	if record.input != input {
		p.removeLocked(id)
		return req, apperr.New("PREPARED_PROMPT_MISMATCH", "提示词或模式已变化，请重新准备")
	}
	if record.translating || record.view.NeedsTranslation {
		return req, apperr.New("PREPARED_PROMPT_NOT_READY", "提示词尚未完整翻译，不能生成")
	}
	req.Prompt, req.NegativePrompt = record.view.Prompt, record.view.Negative
	req.Mode, req.PromptsPrepared, req.PreparedPromptID = input.Mode, true, ""
	if req.Seed == 0 {
		req.Seed = snapshot.profile.Seed
	}
	p.removeLocked(id)
	return req, nil
}

func (p *PromptPreparer) Cancel(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.records[id] == nil {
		return apperr.New("PREPARED_PROMPT_NOT_FOUND", "准备记录不存在、已取消或已消费")
	}
	p.removeLocked(id)
	return nil
}

// Invalidate 在设置保存后取消快照确实变化的记录。同内容保存不影响译文复用。
// 保留失效错误直到下次访问、过期或取消，改回配置也不能恢复旧授权。
func (p *PromptPreparer) Invalidate(snapshot PromptSnapshot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, record := range p.records {
		if record.invalid != nil || reflect.DeepEqual(record.snapshot, snapshot) {
			continue
		}
		record.invalid = apperr.New("PREPARED_PROMPT_CONFIG_CHANGED", "风格、生成档案或接口设置已变化，请重新准备并确认")
		if record.cancel != nil {
			record.cancel()
			record.cancel = nil
		}
	}
}

func (p *PromptPreparer) Clear() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id := range p.records {
		p.removeLocked(id)
	}
}
