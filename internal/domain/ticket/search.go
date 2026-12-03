package ticket

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// 工单搜索语法：搜索框里的一整句话 → 关键词 + 限定条件。
//
// 写法参考 GitHub Issues 的搜索限定词（`is:open assignee:me label:bug created:>2026-01-01`）
// 与 Zendesk 的工单搜索（`status<solved requester:x tags:y`），按本系统的字段取舍，并接受中文键名：
//
//	闪退 "无法登录"                 关键词，空格分开的词都要命中；引号内是一个整体
//	-广告                          排除含这个词的
//	#476 / 476 / TK20261129000476  按编号或单号找单（#476 只认编号）
//	状态:待受理,处理中  status:open  键值条件；逗号分开的值任一命中
//	-标签:已回访                    排除满足条件的
//	受理人:我  assignee:none        人：我 / 无 / 账号 / 名字 / ID
//	创建:>2026-11-01  created:7d   时间：日期、月份、区间（a..b）、近一段时间（7d = 近 7 天，>30d = 30 天以前）
//	评分:<3  rating:none            数字：比较、区间、无
//	is:overdue  has:image  in:title 状态类、「有什么」、只在哪些文字里找
//
// 解析只做语法与取值归一（中文别名 → 规范值、相对时间 → 绝对区间），不碰数据库；
// 翻译成 SQL 在 repository 层（ticketSearchSQL）。认不出的键按普通关键词处理（网址里的冒号也不会被误判），
// 认得出键但值不合法的给出提示并忽略这一条，不让半句话把列表清空。

// 搜索键的取值类型
const (
	SearchTypeEnum   = "enum"   // 固定选项
	SearchTypePerson = "person" // 人：我 / 无 / 账号 / 名字 / ID
	SearchTypeEntity = "entity" // 应用、分类、处理组：无 / ID / 名字
	SearchTypeTag    = "tag"    // 标签：无 / 标签名（不区分大小写的整词）
	SearchTypeText   = "text"   // 包含即可
	SearchTypeDate   = "date"   // 时间区间
	SearchTypeNumber = "number" // 数字区间
)

// 搜索键（规范名）
const (
	SearchKeyStatus    = "status"
	SearchKeyPriority  = "priority"
	SearchKeyAssignee  = "assignee"
	SearchKeyRequester = "requester"
	SearchKeyApp       = "app"
	SearchKeyCategory  = "category"
	SearchKeyGroup     = "group"
	SearchKeyTag       = "tag"
	SearchKeySource    = "source"
	SearchKeySLA       = "sla"
	SearchKeyIs        = "is"
	SearchKeyHas       = "has"
	SearchKeyIn        = "in"
	SearchKeyCreated   = "created"
	SearchKeyUpdated   = "updated"
	SearchKeyResolved  = "resolved"
	SearchKeyRating    = "rating"
	SearchKeyMessages  = "messages"
	SearchKeyID        = "id"
	SearchKeyContact   = "contact"
	SearchKeyPlatform  = "platform"
	SearchKeyVersion   = "version"
	SearchKeyDevice    = "device"
)

// 「进行中」「已有结论」两个状态组
const (
	searchStatusActive = "active"
	searchStatusDone   = "done"
)

// in: 可选的文字范围
const (
	SearchFieldTitle     = "title"
	SearchFieldContent   = "content"
	SearchFieldNote      = "note"
	SearchFieldRequester = "requester"
)

// 搜索长度上限：一句话最多这么多个词 / 条件，单个词最多这么多字
const (
	searchMaxTokens    = 32
	searchMaxTermRunes = 100
)

// SearchOption 枚举键的一个选项。
type SearchOption struct {
	Value   string   `json:"value"`
	Label   string   `json:"label"`
	Aliases []string `json:"aliases,omitempty"`
}

// SearchKey 搜索语法目录里的一个键。控制台的自动补全、语法说明都从这里取，不在前端另写一份。
type SearchKey struct {
	Key     string         `json:"key"`
	Label   string         `json:"label"`
	Aliases []string       `json:"aliases"`
	Type    string         `json:"type"`
	Hint    string         `json:"hint"`
	Example string         `json:"example"`
	Options []SearchOption `json:"options,omitempty"`
	// Suggest=true 的键有取值建议接口（/tickets/search/suggest）
	Suggest bool `json:"suggest,omitempty"`
	// Me / None 是否接受「我」「无」
	Me   bool `json:"me,omitempty"`
	None bool `json:"none,omitempty"`
}

var searchStatusOptions = []SearchOption{
	{Value: searchStatusActive, Label: "进行中", Aliases: []string{"未结", "待处理", "unresolved"}},
	{Value: StatusOpen, Label: "待受理", Aliases: []string{"new", "新"}},
	{Value: StatusProcessing, Label: "处理中"},
	{Value: StatusPending, Label: "等待中", Aliases: []string{"waiting", "hold"}},
	{Value: StatusResolved, Label: "已解决", Aliases: []string{"solved", "解决"}},
	{Value: StatusRejected, Label: "不采纳", Aliases: []string{"驳回"}},
	{Value: StatusClosed, Label: "已关闭", Aliases: []string{"关闭"}},
	{Value: StatusCancelled, Label: "已撤销", Aliases: []string{"canceled", "撤销"}},
	{Value: searchStatusDone, Label: "已有结论", Aliases: []string{"已结", "finished"}},
}

// searchCatalog 搜索语法目录。顺序即控制台补全列表里的顺序。
var searchCatalog = []SearchKey{
	{
		Key: SearchKeyStatus, Label: "状态", Aliases: []string{"状态", "st"}, Type: SearchTypeEnum,
		Hint: "按状态找；进行中 = 待受理、处理中、等待中", Example: "状态:待受理,处理中",
		Options: searchStatusOptions,
	},
	{
		Key: SearchKeyPriority, Label: "优先级", Aliases: []string{"优先级", "p"}, Type: SearchTypeEnum,
		Hint: "紧急、高、中、低", Example: "优先级:紧急,高",
		Options: []SearchOption{
			{Value: PriorityUrgent, Label: "紧急", Aliases: []string{"p0"}},
			{Value: PriorityHigh, Label: "高", Aliases: []string{"p1"}},
			{Value: PriorityNormal, Label: "中", Aliases: []string{"普通", "一般", "p2"}},
			{Value: PriorityLow, Label: "低", Aliases: []string{"p3"}},
		},
	},
	{
		Key: SearchKeyAssignee, Label: "受理人", Aliases: []string{"受理人", "处理人", "负责人", "assign"}, Type: SearchTypePerson,
		Hint: "我、无、管理员账号或名字", Example: "受理人:我", Suggest: true, Me: true, None: true,
	},
	{
		Key: SearchKeyRequester, Label: "提单人", Aliases: []string{"提单人", "反馈人", "用户", "from", "user"}, Type: SearchTypePerson,
		Hint: "账号、昵称、邮箱、用户号码或 ID", Example: "提单人:alice", Suggest: true, Me: true,
	},
	{
		Key: SearchKeyApp, Label: "应用", Aliases: []string{"应用"}, Type: SearchTypeEntity,
		Hint: "应用名、AppKey 或 ID；无 = 平台内部", Example: "应用:远航", Suggest: true, None: true,
	},
	{
		Key: SearchKeyCategory, Label: "分类", Aliases: []string{"分类", "类别", "cat"}, Type: SearchTypeEntity,
		Hint: "分类名、标识或 ID；无 = 未分类", Example: "分类:闪退", Suggest: true, None: true,
	},
	{
		Key: SearchKeyGroup, Label: "处理组", Aliases: []string{"处理组", "组", "team"}, Type: SearchTypeEntity,
		Hint: "处理组名或 ID；无 = 不在任何组", Example: "处理组:客服一组", Suggest: true, None: true,
	},
	{
		Key: SearchKeyTag, Label: "标签", Aliases: []string{"标签", "tags", "label"}, Type: SearchTypeTag,
		Hint: "完整标签名，不区分大小写；无 = 没有标签", Example: "标签:已回访", Suggest: true, None: true,
	},
	{
		Key: SearchKeyCreated, Label: "提交时间", Aliases: []string{"创建", "提交", "提交时间", "创建时间"}, Type: SearchTypeDate,
		Hint: "日期、月份、区间 a..b、今天 / 昨天 / 本周 / 本月，或 7d（近 7 天）、>30d（30 天以前）", Example: "创建:>2026-11-01",
	},
	{
		Key: SearchKeyUpdated, Label: "更新时间", Aliases: []string{"更新", "更新时间", "活跃"}, Type: SearchTypeDate,
		Hint: "写法同提交时间", Example: "更新:7d",
	},
	{
		Key: SearchKeyResolved, Label: "解决时间", Aliases: []string{"解决时间", "结单"}, Type: SearchTypeDate,
		Hint: "写法同提交时间", Example: "解决时间:本月",
	},
	{
		Key: SearchKeyIs, Label: "是", Aliases: []string{"是"}, Type: SearchTypeEnum,
		Hint: "状态，或超时、未指派、待回复、锁定、排队中、重开过、已评价、我关注的", Example: "is:overdue",
		Options: append(append([]SearchOption{}, searchStatusOptions...),
			SearchOption{Value: "overdue", Label: "超时", Aliases: []string{"已超时", "breached"}},
			SearchOption{Value: "unassigned", Label: "未指派", Aliases: []string{"无人受理"}},
			SearchOption{Value: "assigned", Label: "已指派"},
			SearchOption{Value: "awaiting", Label: "待回复", Aliases: []string{"等我回复", "unreplied"}},
			SearchOption{Value: "locked", Label: "已锁定", Aliases: []string{"锁定"}},
			SearchOption{Value: "queued", Label: "排队中", Aliases: []string{"排队"}},
			SearchOption{Value: "reopened", Label: "重开过", Aliases: []string{"重开"}},
			SearchOption{Value: "rated", Label: "已评价", Aliases: []string{"评价"}},
			SearchOption{Value: "mine", Label: "我受理的", Aliases: []string{"我的"}},
			SearchOption{Value: "watching", Label: "我关注的", Aliases: []string{"关注", "watched"}},
		),
	},
	{
		Key: SearchKeyHas, Label: "有", Aliases: []string{"有", "含"}, Type: SearchTypeEnum,
		Hint: "图片、附件、文件、评价、内部备注、客服回复、标签", Example: "has:image",
		Options: []SearchOption{
			{Value: "image", Label: "图片", Aliases: []string{"截图", "img"}},
			{Value: "attachment", Label: "附件", Aliases: []string{"attachments"}},
			{Value: "file", Label: "文件", Aliases: []string{"files"}},
			{Value: "rating", Label: "评价", Aliases: []string{"评分"}},
			{Value: "note", Label: "内部备注", Aliases: []string{"备注", "notes"}},
			{Value: "reply", Label: "客服回复", Aliases: []string{"回复", "replies"}},
			{Value: "tag", Label: "标签", Aliases: []string{"tags"}},
		},
	},
	{
		Key: SearchKeyIn, Label: "只搜", Aliases: []string{"只搜", "范围"}, Type: SearchTypeEnum,
		Hint: "关键词只在标题、对话内容、内部备注或提单人里找", Example: "in:title",
		Options: []SearchOption{
			{Value: SearchFieldTitle, Label: "标题", Aliases: []string{"subject"}},
			{Value: SearchFieldContent, Label: "对话内容", Aliases: []string{"内容", "对话", "正文", "body"}},
			{Value: SearchFieldNote, Label: "内部备注", Aliases: []string{"备注", "notes"}},
			{Value: SearchFieldRequester, Label: "提单人", Aliases: []string{"用户", "反馈人", "user"}},
		},
	},
	{
		Key: SearchKeySLA, Label: "时效", Aliases: []string{"时效"}, Type: SearchTypeEnum,
		Hint: "正常、预警、超时、达标、已暂停", Example: "时效:预警",
		Options: []SearchOption{
			{Value: SLAOnTime, Label: "正常"},
			{Value: SLAWarning, Label: "预警", Aliases: []string{"将到期"}},
			{Value: SLABreached, Label: "超时", Aliases: []string{"已超时"}},
			{Value: SLAMet, Label: "达标"},
			{Value: SLAPaused, Label: "已暂停", Aliases: []string{"暂停"}},
		},
	},
	{
		Key: SearchKeySource, Label: "来源", Aliases: []string{"来源", "渠道"}, Type: SearchTypeEnum,
		Hint: "从哪里提交的", Example: "来源:应用内",
		Options: []SearchOption{
			{Value: SourceApp, Label: "应用内", Aliases: []string{"客户端"}},
			{Value: SourceWeb, Label: "官网", Aliases: []string{"网页"}},
			{Value: SourceConsole, Label: "控制台", Aliases: []string{"后台"}},
			{Value: SourceAPI, Label: "接口"},
			{Value: SourceEmail, Label: "邮件", Aliases: []string{"mail"}},
			{Value: SourceBot, Label: "机器人"},
			{Value: SourceImport, Label: "导入"},
		},
	},
	{
		Key: SearchKeyRating, Label: "评分", Aliases: []string{"评分", "满意度", "星级"}, Type: SearchTypeNumber,
		Hint: "1–5，可写 <3、4..5；无 = 没评价", Example: "评分:<3", None: true,
	},
	{
		Key: SearchKeyMessages, Label: "消息数", Aliases: []string{"消息数", "回复数", "comments"}, Type: SearchTypeNumber,
		Hint: "会话里的消息条数，可写 >10、1..3", Example: "消息数:>10",
	},
	{
		Key: SearchKeyID, Label: "编号", Aliases: []string{"编号"}, Type: SearchTypeNumber,
		Hint: "编号，可写区间 470..480", Example: "编号:470..480",
	},
	{
		Key: SearchKeyContact, Label: "联系方式", Aliases: []string{"联系方式", "联系"}, Type: SearchTypeText,
		Hint: "提交时留的联系方式", Example: "联系方式:138",
	},
	{
		Key: SearchKeyPlatform, Label: "平台", Aliases: []string{"平台", "os"}, Type: SearchTypeText,
		Hint: "客户端平台", Example: "平台:android", Suggest: true,
	},
	{
		Key: SearchKeyVersion, Label: "版本", Aliases: []string{"版本", "ver"}, Type: SearchTypeText,
		Hint: "客户端版本", Example: "版本:3.2", Suggest: true,
	},
	{
		Key: SearchKeyDevice, Label: "设备", Aliases: []string{"设备", "机型"}, Type: SearchTypeText,
		Hint: "客户端设备或浏览器", Example: "设备:小米", Suggest: true,
	},
}

// SearchSyntax 搜索语法目录（给控制台的补全与说明）。
func SearchSyntax() []SearchKey {
	return searchCatalog
}

// SearchKeyByName 按规范名或别名找键（不区分大小写）。
func SearchKeyByName(name string) (*SearchKey, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return nil, false
	}
	for i := range searchCatalog {
		key := &searchCatalog[i]
		if key.Key == name {
			return key, true
		}
		for _, alias := range key.Aliases {
			if strings.ToLower(alias) == name {
				return key, true
			}
		}
	}
	return nil, false
}

func (k *SearchKey) option(value string) (*SearchOption, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	for i := range k.Options {
		opt := &k.Options[i]
		if opt.Value == value || strings.ToLower(opt.Label) == value {
			return opt, true
		}
		for _, alias := range opt.Aliases {
			if strings.ToLower(alias) == value {
				return opt, true
			}
		}
	}
	return nil, false
}

// ─────────────── 解析结果 ───────────────

// SearchTerm 一个关键词。
type SearchTerm struct {
	// Text 要模糊匹配的文字；只按编号找（#476）时为空
	Text   string `json:"text,omitempty"`
	Negate bool   `json:"negate,omitempty"`
	Phrase bool   `json:"phrase,omitempty"`
	// ID 纯数字的词同时按工单编号精确匹配；IDOnly（写成 #476）时只认编号
	ID     int64 `json:"id,omitempty"`
	IDOnly bool  `json:"idOnly,omitempty"`
	// TicketNo 完整单号（TK 开头）：同时按单号精确匹配
	TicketNo bool   `json:"ticketNo,omitempty"`
	Raw      string `json:"raw"`
}

// SearchTimeRange 时间区间 [From, To)，空端表示不限。
type SearchTimeRange struct {
	From *time.Time `json:"from,omitempty"`
	To   *time.Time `json:"to,omitempty"`
}

// SearchNumberRange 数字区间 [Min, Max]，空端表示不限。
type SearchNumberRange struct {
	Min *int64 `json:"min,omitempty"`
	Max *int64 `json:"max,omitempty"`
}

// SearchFilter 一个限定条件。同一条里的多个值任一命中即可；多个条件之间同时满足。
type SearchFilter struct {
	Key    string `json:"key"`
	Negate bool   `json:"negate,omitempty"`
	// Values 枚举键为规范值；人与实体为原文（数字同时按 ID 匹配）
	Values []string `json:"values,omitempty"`
	// Me / None 取值里有「我」「无」
	Me      bool                `json:"me,omitempty"`
	None    bool                `json:"none,omitempty"`
	Times   []SearchTimeRange   `json:"times,omitempty"`
	Numbers []SearchNumberRange `json:"numbers,omitempty"`
	// Raw 用户写下的原文（控制台去掉某个条件时按它从搜索框里删）
	Raw string `json:"raw"`
	// Label 给人看的一句话，例如「状态：待受理、处理中」
	Label string `json:"label"`
}

// SearchQuery 一整句搜索解析后的结果。
type SearchQuery struct {
	Terms   []SearchTerm   `json:"terms,omitempty"`
	Filters []SearchFilter `json:"filters,omitempty"`
	// Fields in: 限定的文字范围；空表示全部
	Fields   []string `json:"fields,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// Empty 什么都没写。
func (q *SearchQuery) Empty() bool {
	return q == nil || (len(q.Terms) == 0 && len(q.Filters) == 0)
}

// HasStatus 搜索里自己写了状态条件（含 is:待受理 这类）。这时列表视图的状态限制让位于搜索。
func (q *SearchQuery) HasStatus() bool {
	if q == nil {
		return false
	}
	for _, f := range q.Filters {
		if f.Key == SearchKeyStatus {
			return true
		}
	}
	return false
}

// ExactLookup 整句只是在按编号 / 单号找单（「476」「#476」「TK…」）：不该受视图状态限制，已结的单也要找得到。
func (q *SearchQuery) ExactLookup() bool {
	if q == nil || len(q.Terms) == 0 || len(q.Filters) > 0 {
		return false
	}
	for _, term := range q.Terms {
		if term.Negate || (term.ID == 0 && !term.TicketNo) {
			return false
		}
	}
	return true
}

// HighlightTerms 要在结果里高亮的词（不含排除词与只认编号的词），去重、长的在前。
func (q *SearchQuery) HighlightTerms() []string {
	if q == nil {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(q.Terms))
	for _, term := range q.Terms {
		if term.Negate || term.Text == "" {
			continue
		}
		lower := strings.ToLower(term.Text)
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, term.Text)
	}
	sort.SliceStable(out, func(i, j int) bool { return utf8.RuneCountInString(out[i]) > utf8.RuneCountInString(out[j]) })
	return out
}

// SearchesField in: 没写时全部范围都搜；写了只搜写到的。
func (q *SearchQuery) SearchesField(field string) bool {
	if q == nil || len(q.Fields) == 0 {
		return true
	}
	for _, f := range q.Fields {
		if f == field {
			return true
		}
	}
	return false
}

// RestrictedFields 是否写了 in:（写了就不再顺带匹配编号与单号）。
func (q *SearchQuery) RestrictedFields() bool {
	return q != nil && len(q.Fields) > 0
}

// ─────────────── 分词 ───────────────

type searchToken struct {
	raw    string
	negate bool
	key    string   // 认出的键名原文（未必在目录里）
	values []string // 键值写法的值（已按逗号分开、去掉引号）
	text   string   // 普通词
	phrase bool
}

var (
	searchOpenQuotes  = map[rune]rune{'"': '"', '“': '”', '「': '」', '『': '』', '\'': '\''}
	searchKeyRunes    = func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
	searchColonRunes  = func(r rune) bool { return r == ':' || r == '：' }
	searchCommaRunes  = func(r rune) bool { return r == ',' || r == '，' || r == '、' }
	searchSpaceRunes  = func(r rune) bool { return unicode.IsSpace(r) || r == '　' }
	searchTicketNoRe  = regexp.MustCompile(`^(?i)TK\d{6,}$`)
	searchDurationRe  = regexp.MustCompile(`^(\d+)\s*(h|d|w|mo|y|小时|天|日|周|星期|个月|月|年)$`)
	searchMonthRe     = regexp.MustCompile(`^(\d{4})[-/.年](\d{1,2})月?$`)
	searchYearRe      = regexp.MustCompile(`^(\d{4})年?$`)
	searchDateFormats = []string{"2006-01-02", "2006/01/02", "2006.01.02", "2006-1-2", "2006/1/2", "2006年1月2日", "20060102"}
)

// tokenizeSearch 按空白切词，引号内的空白不切；`键:值` 的值可以带引号、用逗号写多个。
func tokenizeSearch(input string) []searchToken {
	runes := []rune(input)
	tokens := make([]searchToken, 0, 8)
	i := 0
	for i < len(runes) {
		if searchSpaceRunes(runes[i]) {
			i++
			continue
		}
		start := i
		tok := searchToken{}
		if runes[i] == '-' && i+1 < len(runes) && !searchSpaceRunes(runes[i+1]) {
			tok.negate = true
			i++
		}
		// 整个词是引号短语
		if closing, ok := searchOpenQuotes[runes[i]]; ok {
			j := i + 1
			for j < len(runes) && runes[j] != closing {
				j++
			}
			tok.text = string(runes[i+1 : min(j, len(runes))])
			tok.phrase = true
			if j < len(runes) {
				j++
			}
			i = j
			tok.raw = string(runes[start:i])
			if strings.TrimSpace(tok.text) != "" {
				tokens = append(tokens, tok)
			}
			continue
		}
		// 键名：字母数字，紧跟冒号
		k := i
		for k < len(runes) && searchKeyRunes(runes[k]) {
			k++
		}
		if k > i && k < len(runes) && searchColonRunes(runes[k]) {
			tok.key = string(runes[i:k])
			j := k + 1
			values := make([]string, 0, 2)
			for j < len(runes) && !searchSpaceRunes(runes[j]) {
				if closing, ok := searchOpenQuotes[runes[j]]; ok {
					m := j + 1
					for m < len(runes) && runes[m] != closing {
						m++
					}
					values = append(values, string(runes[j+1:min(m, len(runes))]))
					if m < len(runes) {
						m++
					}
					j = m
				} else {
					m := j
					for m < len(runes) && !searchSpaceRunes(runes[m]) && !searchCommaRunes(runes[m]) {
						m++
					}
					values = append(values, string(runes[j:m]))
					j = m
				}
				if j < len(runes) && searchCommaRunes(runes[j]) {
					j++
				}
			}
			i = j
			tok.raw = string(runes[start:i])
			for _, v := range values {
				if v = strings.TrimSpace(v); v != "" {
					tok.values = append(tok.values, v)
				}
			}
			tokens = append(tokens, tok)
			continue
		}
		j := i
		for j < len(runes) && !searchSpaceRunes(runes[j]) {
			j++
		}
		tok.text = string(runes[i:j])
		i = j
		tok.raw = string(runes[start:i])
		tokens = append(tokens, tok)
	}
	return tokens
}

// ─────────────── 解析 ───────────────

// ParseSearch 解析一整句搜索。now 与 loc 决定「今天」「7d」「2026-11-01」落在哪一段（控制台传浏览器时区）。
func ParseSearch(input string, now time.Time, loc *time.Location) *SearchQuery {
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	query := &SearchQuery{}
	tokens := tokenizeSearch(strings.TrimSpace(input))
	if len(tokens) > searchMaxTokens {
		query.Warnings = append(query.Warnings, fmt.Sprintf("一次最多 %d 个词或条件，后面的已忽略", searchMaxTokens))
		tokens = tokens[:searchMaxTokens]
	}
	fields := map[string]struct{}{}
	for _, tok := range tokens {
		if tok.key == "" {
			query.addTerm(tok)
			continue
		}
		key, ok := SearchKeyByName(tok.key)
		if !ok {
			// 不认识的键：整个原文当关键词（例如网址 https://…）
			text := tok.raw
			if tok.negate {
				text = strings.TrimPrefix(text, "-")
			}
			query.addTerm(searchToken{raw: tok.raw, negate: tok.negate, text: text})
			continue
		}
		if len(tok.values) == 0 {
			query.Warnings = append(query.Warnings, fmt.Sprintf("「%s」后面没写值", key.Label))
			continue
		}
		if key.Key == SearchKeyIn {
			for _, v := range tok.values {
				opt, ok := key.option(v)
				if !ok {
					query.Warnings = append(query.Warnings, fmt.Sprintf("「%s」没有「%s」这一项", key.Label, v))
					continue
				}
				fields[opt.Value] = struct{}{}
			}
			continue
		}
		query.addFilter(key, tok, now, loc)
	}
	for field := range fields {
		query.Fields = append(query.Fields, field)
	}
	sort.Strings(query.Fields)
	return query
}

func (q *SearchQuery) addTerm(tok searchToken) {
	text := strings.TrimSpace(tok.text)
	if text == "" {
		return
	}
	if utf8.RuneCountInString(text) > searchMaxTermRunes {
		text = string([]rune(text)[:searchMaxTermRunes])
		q.Warnings = append(q.Warnings, fmt.Sprintf("关键词最长 %d 个字，超出部分已忽略", searchMaxTermRunes))
	}
	term := SearchTerm{Text: text, Negate: tok.negate, Phrase: tok.phrase, Raw: tok.raw}
	if !tok.phrase {
		if strings.HasPrefix(text, "#") {
			if id, err := strconv.ParseInt(text[1:], 10, 64); err == nil && id > 0 {
				term.ID, term.IDOnly, term.Text = id, true, ""
			}
		} else if id, err := strconv.ParseInt(text, 10, 64); err == nil && id > 0 {
			term.ID = id
		} else if searchTicketNoRe.MatchString(text) {
			term.TicketNo = true
			term.Text = strings.ToUpper(text)
		}
	}
	q.Terms = append(q.Terms, term)
}

func (q *SearchQuery) warnValue(key *SearchKey, value string) {
	q.Warnings = append(q.Warnings, fmt.Sprintf("「%s」没有「%s」这一项", key.Label, value))
}

func (q *SearchQuery) addFilter(key *SearchKey, tok searchToken, now time.Time, loc *time.Location) {
	filter := SearchFilter{Key: key.Key, Negate: tok.negate, Raw: tok.raw}
	labels := make([]string, 0, len(tok.values))
	switch key.Type {
	case SearchTypeEnum:
		if key.Key == SearchKeyIs {
			q.addIsFilter(key, tok)
			return
		}
		for _, v := range tok.values {
			opt, ok := key.option(v)
			if !ok {
				q.warnValue(key, v)
				continue
			}
			filter.Values = appendUnique(filter.Values, expandSearchStatus(key.Key, opt.Value)...)
			labels = append(labels, opt.Label)
		}
	case SearchTypePerson, SearchTypeEntity, SearchTypeTag:
		for _, v := range tok.values {
			switch {
			case key.Me && isSearchMe(v):
				filter.Me = true
				labels = append(labels, "我")
			case key.None && isSearchNone(v):
				filter.None = true
				labels = append(labels, "无")
			default:
				if utf8.RuneCountInString(v) > searchMaxTermRunes {
					v = string([]rune(v)[:searchMaxTermRunes])
				}
				filter.Values = appendUnique(filter.Values, v)
				labels = append(labels, v)
			}
		}
	case SearchTypeText:
		for _, v := range tok.values {
			if utf8.RuneCountInString(v) > searchMaxTermRunes {
				v = string([]rune(v)[:searchMaxTermRunes])
			}
			filter.Values = appendUnique(filter.Values, v)
			labels = append(labels, v)
		}
	case SearchTypeDate:
		for _, v := range tok.values {
			r, ok := parseSearchTimeRange(v, now, loc)
			if !ok {
				q.Warnings = append(q.Warnings, fmt.Sprintf("「%s」看不懂「%s」，可以写 2026-11-01、>2026-11-01、7d 或 本月", key.Label, v))
				continue
			}
			filter.Times = append(filter.Times, r)
			labels = append(labels, v)
		}
	case SearchTypeNumber:
		for _, v := range tok.values {
			if key.None && isSearchNone(v) {
				filter.None = true
				labels = append(labels, "无")
				continue
			}
			r, ok := parseSearchNumberRange(v)
			if !ok {
				q.Warnings = append(q.Warnings, fmt.Sprintf("「%s」看不懂「%s」，可以写 3、>3、1..3", key.Label, v))
				continue
			}
			filter.Numbers = append(filter.Numbers, r)
			labels = append(labels, v)
		}
	}
	if len(labels) == 0 {
		return
	}
	filter.Label = searchFilterLabel(key.Label, labels, tok.negate)
	q.Filters = append(q.Filters, filter)
}

// addIsFilter is: 里的状态值并入状态条件，「我受理的」「未指派」并入受理人条件，其余留在 is 条件里。
func (q *SearchQuery) addIsFilter(key *SearchKey, tok searchToken) {
	status := SearchFilter{Key: SearchKeyStatus, Negate: tok.negate, Raw: tok.raw}
	is := SearchFilter{Key: SearchKeyIs, Negate: tok.negate, Raw: tok.raw}
	assignee := SearchFilter{Key: SearchKeyAssignee, Negate: tok.negate, Raw: tok.raw}
	var statusLabels, isLabels, assigneeLabels []string
	for _, v := range tok.values {
		opt, ok := key.option(v)
		if !ok {
			q.warnValue(key, v)
			continue
		}
		switch {
		case isSearchStatusValue(opt.Value):
			status.Values = appendUnique(status.Values, expandSearchStatus(SearchKeyStatus, opt.Value)...)
			statusLabels = append(statusLabels, opt.Label)
		case opt.Value == "mine":
			assignee.Me = true
			assigneeLabels = append(assigneeLabels, "我")
		case opt.Value == "unassigned":
			assignee.None = true
			assigneeLabels = append(assigneeLabels, "无")
		default:
			is.Values = appendUnique(is.Values, opt.Value)
			isLabels = append(isLabels, opt.Label)
		}
	}
	// 一个 is: 里混写了几类值时，取反只能逐类分开：-is:locked,mine 意为「不是锁定的、也不是我受理的」才说得通，
	// 但「任一命中」的语义跨不了类，这里按每类各自一条处理（同一个原文，控制台去掉时一并去掉）
	if len(statusLabels) > 0 {
		status.Label = searchFilterLabel("状态", statusLabels, tok.negate)
		q.Filters = append(q.Filters, status)
	}
	if len(assigneeLabels) > 0 {
		assignee.Label = searchFilterLabel("受理人", assigneeLabels, tok.negate)
		q.Filters = append(q.Filters, assignee)
	}
	if len(isLabels) > 0 {
		is.Label = searchFilterLabel("是", isLabels, tok.negate)
		q.Filters = append(q.Filters, is)
	}
}

func searchFilterLabel(name string, values []string, negate bool) string {
	label := name + "：" + strings.Join(values, "、")
	if negate {
		label = "排除 " + label
	}
	return label
}

func isSearchStatusValue(value string) bool {
	if value == searchStatusActive || value == searchStatusDone {
		return true
	}
	_, ok := ValidStatuses[value]
	return ok
}

// expandSearchStatus 状态组展开成具体状态。
func expandSearchStatus(key, value string) []string {
	if key != SearchKeyStatus {
		return []string{value}
	}
	switch value {
	case searchStatusActive:
		return []string{StatusOpen, StatusProcessing, StatusPending}
	case searchStatusDone:
		return []string{StatusResolved, StatusRejected, StatusClosed, StatusCancelled}
	default:
		return []string{value}
	}
}

func isSearchMe(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "me", "@me", "我", "自己", "本人":
		return true
	}
	return false
}

func isSearchNone(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "none", "无", "没有", "空", "未指派", "未分类", "null", "-":
		return true
	}
	return false
}

func appendUnique(list []string, values ...string) []string {
	for _, v := range values {
		dup := false
		for _, existing := range list {
			if strings.EqualFold(existing, v) {
				dup = true
				break
			}
		}
		if !dup {
			list = append(list, v)
		}
	}
	return list
}

// ─────────────── 时间 ───────────────

// searchTimePoint 时间值：一段日历区间 [start, end)，或一个时长（相对现在的年龄）。
type searchTimePoint struct {
	start, end time.Time
	age        time.Duration
	relative   bool
}

func parseSearchTimePoint(v string, now time.Time, loc *time.Location) (searchTimePoint, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	switch v {
	case "today", "今天", "今日":
		return searchTimePoint{start: day, end: day.AddDate(0, 0, 1)}, true
	case "yesterday", "昨天", "昨日":
		return searchTimePoint{start: day.AddDate(0, 0, -1), end: day}, true
	case "week", "thisweek", "本周", "这周":
		offset := (int(day.Weekday()) + 6) % 7 // 周一为一周的第一天
		start := day.AddDate(0, 0, -offset)
		return searchTimePoint{start: start, end: start.AddDate(0, 0, 7)}, true
	case "lastweek", "上周":
		offset := (int(day.Weekday()) + 6) % 7
		start := day.AddDate(0, 0, -offset-7)
		return searchTimePoint{start: start, end: start.AddDate(0, 0, 7)}, true
	case "month", "thismonth", "本月", "这个月":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
		return searchTimePoint{start: start, end: start.AddDate(0, 1, 0)}, true
	case "lastmonth", "上月", "上个月":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -1, 0)
		return searchTimePoint{start: start, end: start.AddDate(0, 1, 0)}, true
	case "year", "thisyear", "今年":
		start := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, loc)
		return searchTimePoint{start: start, end: start.AddDate(1, 0, 0)}, true
	}
	if m := searchDurationRe.FindStringSubmatch(v); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil || n <= 0 || n > 3650 {
			return searchTimePoint{}, false
		}
		var from time.Time
		switch m[2] {
		case "h", "小时":
			from = now.Add(-time.Duration(n) * time.Hour)
		case "d", "天", "日":
			from = now.AddDate(0, 0, -n)
		case "w", "周", "星期":
			from = now.AddDate(0, 0, -7*n)
		case "mo", "个月", "月":
			from = now.AddDate(0, -n, 0)
		case "y", "年":
			from = now.AddDate(-n, 0, 0)
		}
		return searchTimePoint{age: now.Sub(from), relative: true}, true
	}
	for _, layout := range searchDateFormats {
		if t, err := time.ParseInLocation(layout, v, loc); err == nil {
			return searchTimePoint{start: t, end: t.AddDate(0, 0, 1)}, true
		}
	}
	if m := searchMonthRe.FindStringSubmatch(v); m != nil {
		year, _ := strconv.Atoi(m[1])
		month, _ := strconv.Atoi(m[2])
		if month >= 1 && month <= 12 {
			start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, loc)
			return searchTimePoint{start: start, end: start.AddDate(0, 1, 0)}, true
		}
	}
	if m := searchYearRe.FindStringSubmatch(v); m != nil {
		year, _ := strconv.Atoi(m[1])
		if year >= 2000 && year <= 2100 {
			start := time.Date(year, 1, 1, 0, 0, 0, 0, loc)
			return searchTimePoint{start: start, end: start.AddDate(1, 0, 0)}, true
		}
	}
	return searchTimePoint{}, false
}

// parseSearchTimeRange 时间条件 → [From, To)。
//
//	日期 / 月份 / 今天这类：落在那一段里；>P 之后、>=P 当天起、<P 之前、<=P 当天止
//	时长（7d）：按「距今多久」比较——单写或 <7d 是近 7 天，>30d 是 30 天以前
//	区间 a..b：从 a 开始到 b 结束，两端可以空（2026-11-01..）
func parseSearchTimeRange(v string, now time.Time, loc *time.Location) (SearchTimeRange, bool) {
	v = strings.TrimSpace(v)
	if left, right, ok := strings.Cut(v, ".."); ok {
		var r SearchTimeRange
		if left = strings.TrimSpace(left); left != "" && left != "*" {
			p, ok := parseSearchTimePoint(left, now, loc)
			if !ok {
				return r, false
			}
			from := p.start
			if p.relative {
				from = now.Add(-p.age)
			}
			r.From = &from
		}
		if right = strings.TrimSpace(right); right != "" && right != "*" {
			p, ok := parseSearchTimePoint(right, now, loc)
			if !ok {
				return r, false
			}
			to := p.end
			if p.relative {
				to = now.Add(-p.age)
			}
			r.To = &to
		}
		if r.From == nil && r.To == nil {
			return r, false
		}
		if r.From != nil && r.To != nil && r.From.After(*r.To) {
			// 30d..7d 与 7d..30d 都按「7 到 30 天以前」理解
			r.From, r.To = r.To, r.From
		}
		return r, true
	}
	op := ""
	for _, candidate := range []string{">=", "<=", ">", "<", "="} {
		if strings.HasPrefix(v, candidate) {
			op = candidate
			v = strings.TrimSpace(v[len(candidate):])
			break
		}
	}
	p, ok := parseSearchTimePoint(v, now, loc)
	if !ok {
		return SearchTimeRange{}, false
	}
	if p.relative {
		edge := now.Add(-p.age)
		switch op {
		case ">", ">=":
			return SearchTimeRange{To: &edge}, true
		default:
			return SearchTimeRange{From: &edge}, true
		}
	}
	start, end := p.start, p.end
	switch op {
	case ">":
		return SearchTimeRange{From: &end}, true
	case ">=":
		return SearchTimeRange{From: &start}, true
	case "<":
		return SearchTimeRange{To: &start}, true
	case "<=":
		return SearchTimeRange{To: &end}, true
	default:
		return SearchTimeRange{From: &start, To: &end}, true
	}
}

// parseSearchNumberRange 数字条件 → [Min, Max]：3、>3、>=3、<3、<=3、1..3（两端可空）。
func parseSearchNumberRange(v string) (SearchNumberRange, bool) {
	v = strings.TrimSpace(v)
	parse := func(s string) (*int64, bool) {
		s = strings.TrimSpace(s)
		if s == "" || s == "*" {
			return nil, true
		}
		n, err := strconv.ParseInt(strings.TrimPrefix(s, "#"), 10, 64)
		if err != nil || n < 0 {
			return nil, false
		}
		return &n, true
	}
	if left, right, ok := strings.Cut(v, ".."); ok {
		lo, ok1 := parse(left)
		hi, ok2 := parse(right)
		if !ok1 || !ok2 || (lo == nil && hi == nil) {
			return SearchNumberRange{}, false
		}
		if lo != nil && hi != nil && *lo > *hi {
			lo, hi = hi, lo
		}
		return SearchNumberRange{Min: lo, Max: hi}, true
	}
	op := ""
	for _, candidate := range []string{">=", "<=", ">", "<", "="} {
		if strings.HasPrefix(v, candidate) {
			op = candidate
			v = v[len(candidate):]
			break
		}
	}
	n, ok := parse(v)
	if !ok || n == nil {
		return SearchNumberRange{}, false
	}
	switch op {
	case ">":
		m := *n + 1
		return SearchNumberRange{Min: &m}, true
	case ">=":
		return SearchNumberRange{Min: n}, true
	case "<":
		m := *n - 1
		return SearchNumberRange{Max: &m}, true
	case "<=":
		return SearchNumberRange{Max: n}, true
	default:
		return SearchNumberRange{Min: n, Max: n}, true
	}
}

// ─────────────── 命中片段 ───────────────

// SearchHit 关键词命中在哪条消息里（列表行据此显示命中的那句话，点开后定位到这条）。
type SearchHit struct {
	MessageID int64  `json:"messageId"`
	Internal  bool   `json:"internal,omitempty"`
	Snippet   string `json:"snippet"`
}

// SearchSnippet 从正文里取出第一个命中词前后的一段，去掉多余空白；没有命中时取开头。
func SearchSnippet(content string, terms []string, width int) string {
	if width <= 0 {
		width = 120
	}
	runes := []rune(strings.Join(strings.Fields(content), " "))
	if len(runes) <= width {
		return string(runes)
	}
	lower := []rune(strings.ToLower(string(runes)))
	at := -1
	for _, term := range terms {
		needle := []rune(strings.ToLower(term))
		if idx := runeIndex(lower, needle); idx >= 0 && (at < 0 || idx < at) {
			at = idx
		}
	}
	if at < 0 {
		return string(runes[:width]) + "…"
	}
	start := at - width/4
	if start < 0 {
		start = 0
	}
	end := start + width
	if end > len(runes) {
		end = len(runes)
		start = max(0, end-width)
	}
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}

func runeIndex(haystack, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
outer:
	for i := 0; i+len(needle) <= len(haystack); i++ {
		for j := range needle {
			if haystack[i+j] != needle[j] {
				continue outer
			}
		}
		return i
	}
	return -1
}

// ─────────────── 返回给前端的搜索说明 ───────────────

// SearchFacets 按状态分的命中数（不受视图的状态限制），控制台搜索时把它填进视图页签的计数。
type SearchFacets struct {
	Statuses map[string]int64 `json:"statuses"`
	// Overdue 进行中且已超时的条数（与「已超时」视图同口径）
	Overdue int64 `json:"overdue"`
	Total   int64 `json:"total"`
}

// SearchInfo 列表接口回传的搜索解读：认出了哪些条件、高亮哪些词、哪里写得不对。
type SearchInfo struct {
	Terms    []string       `json:"terms"`
	Filters  []SearchFilter `json:"filters"`
	Fields   []string       `json:"fields,omitempty"`
	Warnings []string       `json:"warnings,omitempty"`
	// StatusFromQuery 状态由搜索条件决定（写了状态条件，或只是按编号找单），视图的状态限制没有生效
	StatusFromQuery bool          `json:"statusFromQuery"`
	ExactLookup     bool          `json:"exactLookup"`
	Facets          *SearchFacets `json:"facets,omitempty"`
}

// Info 解析结果 → 回传给前端的说明。
func (q *SearchQuery) Info() *SearchInfo {
	if q == nil {
		return nil
	}
	info := &SearchInfo{
		Terms:       q.HighlightTerms(),
		Filters:     q.Filters,
		Fields:      q.Fields,
		Warnings:    q.Warnings,
		ExactLookup: q.ExactLookup(),
	}
	if info.Terms == nil {
		info.Terms = []string{}
	}
	if info.Filters == nil {
		info.Filters = []SearchFilter{}
	}
	info.StatusFromQuery = q.HasStatus() || info.ExactLookup
	return info
}

// ─────────────── 取值建议 ───────────────

// SuggestQuery 搜索框补全某个键的取值时的范围。
type SuggestQuery struct {
	Key    string
	Prefix string
	Kind   string
	AppID  *int64
	Limit  int
}

// SearchSuggestion 某个键的一个候选值。Value 是写进搜索框的值，Label 给人看。
type SearchSuggestion struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
	Count int64  `json:"count"`
}
