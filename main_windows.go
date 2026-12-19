package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	w "github.com/lxn/win"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	W      = 1010
	H      = 660
	ink    = 0x38281b
	muted  = 0x89796a
	accent = 0x716409
	white  = 0xffffff
	paper  = 0xf9f7f4
	line   = 0xeee8e2
	coral  = 0x495cc6
	blue   = 0xbd6635
)

var (
	hwnd    w.HWND
	dc      w.HDC
	fonts   = map[int32]w.HFONT{}
	opaque  = syscall.NewLazyDLL("gdi32.dll").NewProc("ExtTextOutW")
	day     = midnight(time.Now())
	state   State
	remote  []Event
	days    map[string][]Event
	offset  int
	status  = "端末内の予定"
	mode    string
	editing Event
	fields  []w.HWND
	busy    bool
	done    = make(chan func(), 1)
	hits    []hit
)

type hit struct {
	r  w.RECT
	fn func()
}

func u(s string) *uint16 { return syscall.StringToUTF16Ptr(strings.ReplaceAll(s, "\x00", "")) }
func box(x, y, width, height int32, c uint32) {
	r := w.RECT{Left: x, Top: y, Right: x + width, Bottom: y + height}
	w.SetBkColor(dc, w.COLORREF(c))
	opaque.Call(uintptr(dc), 0, 0, 2, uintptr(unsafe.Pointer(&r)), 0, 0, 0)
}
func font(size int32) w.HFONT {
	if fonts[size] == 0 {
		f := w.LOGFONT{LfHeight: -size, LfWeight: 400, LfQuality: 5}
		if size >= 18 {
			f.LfWeight = 700
		}
		copy(f.LfFaceName[:], syscall.StringToUTF16("Yu Gothic UI"))
		fonts[size] = w.CreateFontIndirect(&f)
	}
	return fonts[size]
}
func label(x, y, width, h, size int32, c uint32, s string) {
	r := w.RECT{Left: x, Top: y, Right: x + width, Bottom: y + h}
	w.SelectObject(dc, w.HGDIOBJ(font(size)))
	w.SetTextColor(dc, w.COLORREF(c))
	w.DrawTextEx(dc, u(s), -1, &r, w.DT_SINGLELINE|w.DT_VCENTER|w.DT_END_ELLIPSIS|w.DT_NOPREFIX, nil)
}
func area(x, y, a, b int32, f func()) {
	hits = append(hits, hit{w.RECT{Left: x, Top: y, Right: x + a, Bottom: y + b}, f})
}
func button(x, y, a int32, s string, c uint32, f func()) {
	box(x, y, a, 34, c)
	fg := uint32(white)
	if c == paper || c == line {
		fg = ink
	}
	label(x+10, y, a-14, 34, 15, fg, s)
	area(x, y, a, 34, f)
}
func redraw()        { w.InvalidateRect(hwnd, nil, false) }
func alert(s string) { w.MessageBox(hwnd, u(s), u("Koyomi"), w.MB_OK) }
func confirm(s string) bool {
	return w.MessageBox(hwnd, u(s), u("Koyomi"), w.MB_YESNO|w.MB_DEFBUTTON2) == w.IDYES
}
func rebuild() {
	events := append([]Event{}, state.Local...)
	events = append(events, state.Google...)
	events = append(events, remote...)
	days = index(grid(day), events)
	offset = 0
	redraw()
}
func choose(t time.Time) {
	changed := !grid(day).Equal(grid(t))
	day = t
	offset = 0
	if changed {
		rebuild()
		if state.Token != nil || len(state.Feeds) > 0 {
			syncNow()
		}
	}
	redraw()
}
func month(n int) { choose(day.AddDate(0, n, 1-day.Day())) }
func paint() {
	var ps w.PAINTSTRUCT
	screen := w.BeginPaint(hwnd, &ps)
	dc = w.CreateCompatibleDC(screen)
	bmp := w.CreateCompatibleBitmap(screen, W, H)
	old := w.SelectObject(dc, w.HGDIOBJ(bmp))
	w.SetBkMode(dc, w.TRANSPARENT)
	hits = nil
	box(0, 0, W, H, white)
	box(720, 0, 290, H, paper)
	label(20, 15, 122, 44, 24, accent, "Koyomi")
	label(160, 15, 200, 44, 26, ink, day.Format("2006年 1月"))
	button(518, 20, 42, " ＜", paper, func() { month(-1) })
	button(565, 20, 88, "  今日", paper, func() { choose(midnight(time.Now())) })
	button(658, 20, 44, " ＞", paper, func() { month(1) })
	for i, s := range []string{"日", "月", "火", "水", "木", "金", "土"} {
		c := uint32(muted)
		if i == 0 {
			c = coral
		}
		if i == 6 {
			c = blue
		}
		label(58+int32(i)*98, 70, 40, 30, 14, c, s)
	}
	box(17, 105, 687, 493, line)
	start := grid(day)
	today := midnight(time.Now())
	for i := int32(0); i < 42; i++ {
		t := start.AddDate(0, 0, int(i))
		x, y := 18+i%7*98, 106+i/7*82
		bg, fg := uint32(white), uint32(ink)
		if t.Month() != day.Month() {
			bg = paper
			fg = muted
		}
		if t.Equal(day) {
			bg = 0xecefe0
			box(x, y, 97, 81, accent)
			box(x+2, y+2, 93, 77, bg)
		} else {
			box(x, y, 97, 81, bg)
		}
		if t.Equal(today) {
			box(x+5, y+4, 29, 23, accent)
			fg = white
		}
		label(x+9, y+3, 32, 24, 16, fg, fmt.Sprint(t.Day()))
		list := days[t.Format(date)]
		if len(list) > 2 {
			label(x+58, y+3, 34, 24, 13, muted, fmt.Sprintf("+%d", len(list)-2))
		}
		for j, e := range list {
			if j >= 2 {
				break
			}
			yy := y + 31 + int32(j)*23
			box(x+6, yy, 3, 17, color(e))
			label(x+12, yy-2, 81, 21, 13, color(e), e.Title)
		}
		area(x, y, 97, 81, func() { choose(t) })
	}
	button(18, 610, 84, "同期", accent, syncNow)
	button(110, 610, 104, "接続設定", paper, settings)
	button(222, 610, 122, "ICS 書き出し", paper, writeFile)
	label(360, 610, 342, 34, 14, muted, status)
	if mode == "" {
		agenda()
	} else {
		form()
	}
	w.BitBlt(screen, 0, 0, W, H, dc, 0, 0, w.SRCCOPY)
	w.SelectObject(dc, old)
	w.DeleteObject(w.HGDIOBJ(bmp))
	w.DeleteDC(dc)
	w.EndPaint(hwnd, &ps)
}
func color(e Event) uint32 {
	if e.Source == "端末" {
		return accent
	}
	if e.Source == "Google" {
		return blue
	}
	return coral
}
func agenda() {
	label(740, 16, 250, 45, 24, ink, day.Format("1月2日")+"  ("+string([]rune("日月火水木金土")[day.Weekday()])+")")
	button(740, 75, 250, "＋  端末に予定を追加", accent, func() { edit(Event{Source: "端末"}) })
	if state.Token != nil {
		button(740, 116, 250, "＋  Google に追加", blue, func() { edit(Event{Source: "Google"}) })
	}
	list := days[day.Format(date)]
	label(740, 164, 240, 30, 14, muted, fmt.Sprintf("予定   %d 件", len(list)))
	for i := offset; i < len(list) && i < offset+5; i++ {
		e := list[i]
		y := int32(204 + 78*(i-offset))
		box(740, y, 250, 70, white)
		box(740, y, 4, 70, color(e))
		s := e.Start.Local().Format("15:04") + " – " + e.End.Local().Format("15:04")
		if e.All {
			s = "終日"
		}
		label(754, y+5, 230, 25, 14, color(e), s+"   "+e.Source)
		label(754, y+30, 228, 32, 17, ink, e.Title)
		area(740, y, 250, 70, func() {
			if e.ID == "" {
				alert(e.Title + "\n" + e.Start.Format(stamp) + " – " + e.End.Format(stamp) + "\n購読中の予定は読み取り専用です")
			} else {
				edit(e)
			}
		})
	}
	if offset > 0 {
		button(740, 610, 90, "前へ", line, func() { offset -= 5; redraw() })
	}
	if offset+5 < len(list) {
		button(900, 610, 90, "次へ", line, func() { offset += 5; redraw() })
	}
}
func input(y int32, value string) {
	h := w.CreateWindowEx(w.WS_EX_CLIENTEDGE, u("EDIT"), u(value), w.WS_VISIBLE|w.WS_CHILD|w.WS_TABSTOP|w.ES_AUTOHSCROLL, 740, y, 250, 31, hwnd, 0, w.GetModuleHandle(nil), nil)
	w.SendMessage(h, w.WM_SETFONT, uintptr(font(16)), 1)
	fields = append(fields, h)
	w.SetFocus(fields[0])
}
func value(i int) string {
	b := make([]uint16, 32768)
	w.SendMessage(fields[i], w.WM_GETTEXT, uintptr(len(b)), uintptr(unsafe.Pointer(&b[0])))
	return strings.TrimSpace(syscall.UTF16ToString(b))
}
func closeForm() {
	for _, h := range fields {
		w.DestroyWindow(h)
	}
	fields = nil
	mode = ""
	w.SetFocus(hwnd)
	redraw()
}
func settings() { mode = "設定"; input(214, ""); redraw() }
func edit(e Event) {
	mode = "予定"
	editing = e
	if e.ID == "" {
		e.Start = day.Add(9 * time.Hour)
		e.End = e.Start.Add(time.Hour)
	}
	l := stamp
	if e.All {
		l = date
	}
	input(105, e.Title)
	input(189, e.Start.Local().Format(l))
	input(273, e.End.Local().Format(l))
	redraw()
}
func form() {
	button(740, 610, 122, "閉じる", line, closeForm)
	if mode == "設定" {
		label(740, 15, 240, 50, 22, ink, "カレンダー接続")
		if state.Token == nil {
			button(740, 77, 250, "Google 接続  /  JSON を選択", blue, connect)
		} else {
			button(740, 77, 250, "Google 接続を解除", blue, disconnect)
		}
		label(740, 170, 250, 36, 15, ink, "ICS 購読 URL（https://）")
		button(740, 258, 250, "購読を追加", accent, subscribe)
		label(740, 323, 250, 32, 15, muted, fmt.Sprintf("購読中   %d 件", len(state.Feeds)))
		if len(state.Feeds) > 0 {
			button(740, 370, 250, "すべての購読を解除", line, clearFeeds)
		}
		return
	}
	label(740, 15, 250, 45, 21, ink, editing.Source+" の予定")
	for i, s := range []string{"件名", "開始", "終了"} {
		label(740, 74+84*int32(i), 250, 28, 15, ink, s)
	}
	label(740, 316, 250, 26, 14, muted, "日時   2026-12-24 09:00")
	label(740, 343, 250, 26, 14, muted, "終日は日付のみ。終了日は含みません")
	button(740, 400, 250, "保存", accent, func() { commit(false) })
	if editing.ID != "" {
		button(740, 448, 250, "削除", coral, func() { commit(true) })
	}
}
func store(s State) bool {
	if err := save(s); err != nil {
		alert(err.Error())
		return false
	}
	state = s
	rebuild()
	return true
}
func run(job func(*State) error, after func()) {
	busy = true
	status = "処理中…"
	redraw()
	s := state
	go func() {
		err := job(&s)
		done <- func() {
			busy = false
			if err != nil {
				status = "処理失敗"
				redraw()
				alert(err.Error())
				return
			}
			status = "完了  " + time.Now().Format("15:04")
			if store(s) {
				after()
			}
		}
		w.PostMessage(hwnd, w.WM_APP, 0, 0)
	}()
}
func syncNow() {
	from := grid(day)
	var all []Event
	var warnings []string
	run(func(s *State) error {
		if s.Token != nil {
			if err := s.google(from, nil, false); err != nil {
				warnings = append(warnings, err.Error()+"（前回の取得分を保持）")
			}
		}
		for i, url := range s.Feeds {
			v, err := feed(url, from)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("購読 %d を表示できません", i+1))
				continue
			}
			all = append(all, v...)
		}
		return nil
	}, func() {
		remote = all
		rebuild()
		if len(warnings) > 0 {
			status = "同期エラー"
			alert(strings.Join(warnings, "\n"))
		}
	})
}
func commit(del bool) {
	e := editing
	if del {
		if !confirm(e.Source + " から「" + e.Title + "」を削除しますか？") {
			return
		}
	} else {
		v, err := parse(value(0), value(1), value(2))
		if err != nil {
			alert(err.Error())
			return
		}
		v.Source = e.Source
		v.Tag = e.Tag
		v.ID = e.ID
		e = v
	}
	if e.Source == "Google" {
		run(func(s *State) error { return s.google(grid(day), &e, del) }, func() { closeForm(); syncNow() })
		return
	}
	s := state
	s.Local = nil
	for _, old := range state.Local {
		if old.ID != e.ID {
			s.Local = append(s.Local, old)
		}
	}
	if !del {
		if e.ID == "" {
			var id [16]byte
			rand.Read(id[:])
			e.ID = fmt.Sprintf("%x", id)
		}
		s.Local = append(s.Local, e)
	}
	if store(s) {
		closeForm()
	}
}
func chooseFile(write bool) string {
	var buf [4096]uint16
	o := w.OPENFILENAME{HwndOwner: hwnd, LpstrFile: &buf[0], NMaxFile: 4096, Flags: w.OFN_NOCHANGEDIR | w.OFN_PATHMUSTEXIST}
	o.LStructSize = uint32(unsafe.Sizeof(o))
	if write {
		o.LpstrDefExt = u("ics")
		o.Flags |= w.OFN_OVERWRITEPROMPT
		if !w.GetSaveFileName(&o) {
			return ""
		}
	} else {
		o.Flags |= w.OFN_FILEMUSTEXIST
		if !w.GetOpenFileName(&o) {
			return ""
		}
	}
	return syscall.UTF16ToString(buf[:])
}
func writeFile() {
	if len(state.Local) == 0 {
		alert("書き出せる端末の予定がありません")
		return
	}
	path := chooseFile(true)
	if path == "" {
		return
	}
	var b bytes.Buffer
	err := export(&b, state.Local)
	if err == nil {
		err = os.WriteFile(path, b.Bytes(), 0600)
	}
	if err != nil {
		alert(err.Error())
	} else {
		alert("端末の予定を ICS に保存しました")
	}
}
func connect() {
	path := chooseFile(false)
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	var cfg struct {
		Installed struct {
			ID     string `json:"client_id"`
			Secret string `json:"client_secret"`
		}
	}
	if err != nil || json.Unmarshal(b, &cfg) != nil || cfg.Installed.ID == "" {
		alert("Google デスクトップ用 OAuth JSON を選択してください")
		return
	}
	run(func(s *State) error {
		s.Client = cfg.Installed.ID
		s.Secret = cfg.Installed.Secret
		return s.login(func(url string) { w.ShellExecute(0, u("open"), u(url), nil, nil, 1) })
	}, func() { closeForm(); syncNow() })
}
func disconnect() {
	if confirm("この端末の Google 接続情報とキャッシュを削除しますか？") {
		s := state
		s.Token = nil
		s.Client = ""
		s.Secret = ""
		s.Google = nil
		if store(s) {
			closeForm()
		}
	}
}
func subscribe() {
	addr := strings.Replace(value(0), "webcal://", "https://", 1)
	for _, v := range state.Feeds {
		if v == addr {
			alert("登録済みです")
			return
		}
	}
	run(func(s *State) error {
		if _, err := feed(addr, grid(day)); err != nil {
			return errors.New("購読できません。URL と ICS 形式を確認してください")
		}
		s.Feeds = append(s.Feeds, addr)
		return nil
	}, func() { closeForm(); syncNow() })
}
func clearFeeds() {
	if confirm("すべての ICS 購読を解除しますか？") {
		s := state
		s.Feeds = nil
		if store(s) {
			remote = nil
			closeForm()
			rebuild()
		}
	}
}
func proc(h w.HWND, msg uint32, a, b uintptr) uintptr {
	switch msg {
	case w.WM_APP:
		select {
		case fn := <-done:
			fn()
		default:
		}
		return 0
	case w.WM_ERASEBKGND:
		return 1
	case w.WM_PAINT:
		paint()
		return 0
	case w.WM_LBUTTONDOWN:
		x, y := int32(b&65535), int32(b>>16)
		if !busy && (mode == "" || x >= 720) {
			for _, v := range hits {
				r := v.r
				if x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom {
					v.fn()
					break
				}
			}
		}
		return 0
	case w.WM_CLOSE:
		if busy && !confirm("処理中です。終了すると同期結果を確認できません。終了しますか？") {
			return 0
		}
	case w.WM_DESTROY:
		w.PostQuitMessage(0)
		return 0
	}
	return w.DefWindowProc(h, msg, a, b)
}
func main() {
	runtime.LockOSThread()
	lock, err := syscall.UTF16PtrFromString("Local\\KoyomiCalendar")
	if err != nil {
		return
	}
	mutex, _, code := syscall.NewLazyDLL("kernel32.dll").NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(lock)))
	if mutex == 0 || code == syscall.Errno(183) {
		alert("Koyomi は既に起動しています")
		return
	}
	if err := load(&state); err != nil {
		alert(err.Error())
		return
	}
	cl := w.WNDCLASSEX{HInstance: w.GetModuleHandle(nil), LpszClassName: u("KoyomiWindow"), LpfnWndProc: syscall.NewCallback(proc), HCursor: w.LoadCursor(0, w.MAKEINTRESOURCE(w.IDC_ARROW))}
	cl.CbSize = uint32(unsafe.Sizeof(cl))
	if w.RegisterClassEx(&cl) == 0 {
		alert("ウィンドウ登録エラー")
		return
	}
	style := uint32(w.WS_CAPTION | w.WS_SYSMENU | w.WS_MINIMIZEBOX | w.WS_CLIPCHILDREN)
	r := w.RECT{Right: W, Bottom: H}
	w.AdjustWindowRect(&r, style, false)
	hwnd = w.CreateWindowEx(0, cl.LpszClassName, u("Koyomi   |   カレンダー"), style, w.CW_USEDEFAULT, w.CW_USEDEFAULT, r.Right-r.Left, r.Bottom-r.Top, 0, 0, cl.HInstance, nil)
	if hwnd == 0 {
		alert("起動エラー")
		return
	}
	rebuild()
	w.ShowWindow(hwnd, w.SW_SHOW)
	if state.Token != nil || len(state.Feeds) > 0 {
		status = "前回の表示分  /  同期で更新"
	}
	var m w.MSG
	for w.GetMessage(&m, 0, 0, 0) > 0 {
		if m.Message == w.WM_KEYDOWN && mode != "" && !busy {
			if m.WParam == w.VK_ESCAPE {
				closeForm()
				continue
			}
			if m.WParam == w.VK_TAB {
				for i, h := range fields {
					if h == m.HWnd {
						w.SetFocus(fields[(i+1)%len(fields)])
						break
					}
				}
				continue
			}
		}
		w.TranslateMessage(&m)
		w.DispatchMessage(&m)
	}
}
