package logs

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fatih/color"
)

/*
	格式化处理，基于 slog.Handler 实现
	默认输出格式:
		[信息] 2006-01-02 15:04:05 format.go:12 [tag] 默认输出 key=value
*/

// IFormatter 格式化接口，自定义输出格式
// attrs 包含 With 绑定的属性和本次日志调用的属性
type IFormatter interface {
	Formatter(e *Entity, msg string, attrs ...slog.Attr) string
}

// FormatFunc 函数类型适配 IFormatter
type FormatFunc func(e *Entity, msg string, attrs ...slog.Attr) string

func (f FormatFunc) Formatter(e *Entity, msg string, attrs ...slog.Attr) string {
	return f(e, msg, attrs...)
}

// 默认格式化器变量
var (
	DefaultFormatter = FormatFunc(defaultFormat)
	TimeFormatter    = FormatFunc(timeFormat)
	JsonFormatter    = FormatFunc(jsonFormat)
)

// defaultFormat 默认格式：[tags] msg key=value
func defaultFormat(e *Entity, msg string, attrs ...slog.Attr) string {
	var b strings.Builder
	for _, t := range e.GetTag() {
		b.WriteString("[")
		b.WriteString(t)
		b.WriteString("]")
	}
	b.WriteString(msg)
	for _, a := range attrs {
		b.WriteByte(' ')
		b.WriteString(a.String())
	}
	return b.String()
}

// timeFormat 时间格式：HH:MM:SS [tags] msg key=value
func timeFormat(e *Entity, msg string, attrs ...slog.Attr) string {
	var b strings.Builder
	b.WriteString(time.Now().Format(time.TimeOnly))
	b.WriteByte(' ')
	for _, t := range e.GetTag() {
		b.WriteString("[")
		b.WriteString(t)
		b.WriteString("]")
	}
	b.WriteString(msg)
	for _, a := range attrs {
		b.WriteByte(' ')
		b.WriteString(a.String())
	}
	return b.String()
}

// jsonFormat JSON 格式，attrs 嵌入 JSON 对象
func jsonFormat(e *Entity, msg string, attrs ...slog.Attr) string {
	m := map[string]interface{}{
		"level": e.GetName(),
		"time":  time.Now().Format(time.DateTime),
		"tag":   e.GetTag(),
		"msg":   msg,
	}
	for _, a := range attrs {
		m[a.Key] = a.Value.Any()
	}
	b, _ := json.Marshal(m)
	return string(b)
}

//================================= handlerConfig =================================

// handlerConfig textHandler 的配置
type handlerConfig struct {
	level     slog.Leveler    // 等级控制
	name      string          // 实体名称
	tags      []string        // 标签
	color     color.Attribute // 颜色
	showColor bool            // 是否显示颜色
	formatter IFormatter      // 自定义格式化器（可选）
	showTime  bool            // 是否显示时间
	showFile  bool            // 是否显示文件位置
}

//================================= textHandler =================================

// textHandler 自定义 slog.Handler，实现文本格式化输出
type textHandler struct {
	w     io.Writer
	cfg   handlerConfig
	attrs []slog.Attr
	mu    sync.Mutex
}

func newTextHandler(w io.Writer, cfg *handlerConfig) slog.Handler {
	h := &textHandler{w: w, cfg: *cfg}
	// 无自定义格式化器时，默认显示时间和文件
	if h.cfg.formatter == nil {
		h.cfg.showTime = true
		h.cfg.showFile = true
	}
	return h
}

func (h *textHandler) Enabled(_ context.Context, l slog.Level) bool {
	minLevel := slog.LevelInfo
	if h.cfg.level != nil {
		minLevel = h.cfg.level.Level()
	}
	return l >= minLevel
}

func (h *textHandler) Handle(_ context.Context, r slog.Record) error {
	var output string

	// 收集所有 attrs：pre-bound + record
	allAttrs := make([]slog.Attr, 0, len(h.attrs)+r.NumAttrs())
	allAttrs = append(allAttrs, h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		allAttrs = append(allAttrs, a)
		return true
	})

	if h.cfg.formatter != nil {
		// 使用自定义 IFormatter，formatter 完全控制输出格式
		entity := &Entity{name: h.cfg.name, tags: h.cfg.tags}
		output = h.cfg.formatter.Formatter(entity, r.Message, allAttrs...)
	} else {
		// 默认格式化（含 name/time/file/tags/msg/attrs）
		output = h.defaultFormat(r, allAttrs)
	}

	if !strings.HasSuffix(output, "\n") {
		output += "\n"
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	data := []byte(output)
	// 仅当显式启用颜色且配置了非默认颜色时着色
	// color.Attribute(0) 即 color.Reset，等同于无颜色，跳过避免冗余 ANSI 码
	if h.cfg.showColor && h.cfg.color != 0 {
		data = []byte(color.New(h.cfg.color).Sprint(output))
	}

	_, err := h.w.Write(data)
	return err
}

// defaultFormat 默认格式化：[name] date time file [tags] message attrs
func (h *textHandler) defaultFormat(r slog.Record, attrs []slog.Attr) string {
	var buf bytes.Buffer

	// [name]
	if h.cfg.name != "" {
		buf.WriteString("[")
		buf.WriteString(h.cfg.name)
		buf.WriteString("] ")
	}

	// time
	if h.cfg.showTime && !r.Time.IsZero() {
		buf.WriteString(r.Time.Format("2006-01-02 15:04:05"))
		buf.WriteByte(' ')
	}

	// caller file:line
	if h.cfg.showFile && r.PC != 0 {
		f, l := sourceLine(r.PC)
		if f != "" {
			buf.WriteString(f)
			buf.WriteByte(':')
			buf.WriteString(strconv.Itoa(l))
			buf.WriteByte(' ')
		}
	}

	// tags
	for _, tag := range h.cfg.tags {
		buf.WriteString("[")
		buf.WriteString(tag)
		buf.WriteString("]")
	}

	// message
	buf.WriteString(r.Message)

	// attrs
	for _, a := range attrs {
		writeAttr(&buf, a)
	}

	return buf.String()
}

func (h *textHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	newAttrs := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	newAttrs = append(newAttrs, h.attrs...)
	newAttrs = append(newAttrs, attrs...)
	return &textHandler{
		w:     h.w,
		cfg:   h.cfg,
		attrs: newAttrs,
	}
}

func (h *textHandler) WithGroup(name string) slog.Handler {
	// 简化实现：不改变行为
	return h
}

//================================= multiHandler =================================

// multiHandler 多输出 handler，将日志分发到多个子 handler
type multiHandler struct {
	mu        sync.RWMutex
	handlers  []slog.Handler
	level     slog.Leveler
	formatter IFormatter
}

func newMultiHandler(level slog.Leveler) *multiHandler {
	return &multiHandler{level: level}
}

func (m *multiHandler) Enabled(ctx context.Context, l slog.Level) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, h := range m.handlers {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (m *multiHandler) Handle(ctx context.Context, r slog.Record) error {
	m.mu.RLock()
	handlers := make([]slog.Handler, len(m.handlers))
	copy(handlers, m.handlers)
	m.mu.RUnlock()

	// 收集第一个错误，但不中断其他 handler 的输出
	var firstErr error
	for _, h := range handlers {
		if h.Enabled(ctx, r.Level) {
			if err := h.Handle(ctx, r.Clone()); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (m *multiHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	m.mu.RLock()
	defer m.mu.RUnlock()
	handlers := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		handlers[i] = h.WithAttrs(attrs)
	}
	return &multiHandler{
		handlers:  handlers,
		level:     m.level,
		formatter: m.formatter,
	}
}

func (m *multiHandler) WithGroup(name string) slog.Handler {
	m.mu.RLock()
	defer m.mu.RUnlock()
	handlers := make([]slog.Handler, len(m.handlers))
	for i, h := range m.handlers {
		handlers[i] = h.WithGroup(name)
	}
	return &multiHandler{
		handlers:  handlers,
		level:     m.level,
		formatter: m.formatter,
	}
}

// addHandler 添加子 handler
func (m *multiHandler) addHandler(h slog.Handler) {
	m.mu.Lock()
	m.handlers = append(m.handlers, h)
	m.mu.Unlock()
}

// setHandlers 设置子 handlers（覆盖）
func (m *multiHandler) setHandlers(hs []slog.Handler) {
	m.mu.Lock()
	m.handlers = hs
	m.mu.Unlock()
}

// rebuild 重建所有子 handlers
func (m *multiHandler) rebuild(hs []slog.Handler) {
	m.mu.Lock()
	m.handlers = hs
	m.mu.Unlock()
}

// getFormatter 获取格式化器
func (m *multiHandler) getFormatter() IFormatter {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.formatter
}

// setFormatter 设置格式化器
func (m *multiHandler) setFormatter(f IFormatter) {
	m.mu.Lock()
	m.formatter = f
	m.mu.Unlock()
}

//================================= 辅助函数 =================================

// writeAttr 写入属性到 buffer
func writeAttr(buf *bytes.Buffer, a slog.Attr) {
	buf.WriteByte(' ')
	buf.WriteString(a.Key)
	buf.WriteByte('=')
	buf.WriteString(a.Value.String())
}

// sourceLine 从 PC 获取文件名和行号
func sourceLine(pc uintptr) (string, int) {
	if pc == 0 {
		return "", 0
	}
	fn := runtime.FuncForPC(pc - 1)
	if fn == nil {
		return "", 0
	}
	file, line := fn.FileLine(pc - 1)
	// 短文件名
	if idx := strings.LastIndex(file, "/"); idx >= 0 {
		file = file[idx+1:]
	}
	if idx := strings.LastIndex(file, "\\"); idx >= 0 {
		file = file[idx+1:]
	}
	return file, line
}
