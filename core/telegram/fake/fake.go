package fake

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
	"github.com/thedavidweng/tg-drive/core/telegram"
)

// Client is an in-memory fake Telegram client for tests.
type Client struct {
	mu          sync.Mutex
	statePath   string // non-empty: persist state across processes (NewPersistent)
	user        *telegram.User
	loggedIn    bool
	channels    map[int64]*telegram.Channel
	messages    map[int64][]telegram.Message
	forumTopics map[int64]map[int]telegram.ForumTopic
	// discussion maps a drive channel id to its linked discussion group
	// channel id (ADR 0018). threadRoots maps a forwarded header message id
	// inside a discussion group to the original channel post id.
	discussion  map[int64]int64
	threadRoots map[int64]int64
	nextID      int
	nextChID    int64
	code        string
	password    string
	failCode    bool
	// loginFloodWait makes Login fail with a FloodWaitError of this many
	// seconds before any code is sent.
	loginFloodWait int
	// mediaFloodWait makes every media body read (DownloadMedia and
	// non-empty ReadMediaRange) fail with a FloodWaitError of this many
	// seconds; metadata-only range reads still succeed.
	mediaFloodWait int

	nextGroupedID      int64
	failUpload         bool
	failReply          bool
	failDelete         bool
	failDeleteAfterOne bool
	deleteCalls        int
	failEditText       bool
	denyPerms          bool
	// failCommentEdit and failCommentDelete fail discussion-thread comment
	// edits and deletes only, leaving drive-channel media writes working.
	failCommentEdit   bool
	failCommentDelete bool

	// Resumable-upload simulation knobs. The resumable path only engages
	// above ResumableBigFileBytes, matching the real adapter's uploader
	// selection; resumableThreshold lowers that cutoff for tests. partSize
	// overrides the default part size so tests can exercise multi-part files
	// without large fixtures; failUploadAfterParts fails the upload once that
	// many parts are confirmed (state stays persisted for resume);
	// partSubmissions counts every part byte-transfer attempt across uploads.
	resumableThreshold   int
	partSize             int
	failUploadAfterParts int
	partSubmissions      int64

	// transferDelay is how long each resumable part, each media download,
	// and each non-empty media range read
	// takes; the wait ends early with the context's error on cancellation.
	transferDelay time.Duration

	// truncateHistory limits history reads to the newest N messages without
	// reporting completion, simulating a Telegram pagination quirk. 0 disables.
	truncateHistory int

	// Saved Messages knobs (td import saved): savedUnavailable makes the
	// saved chat unreadable, failSavedDelete rejects saved deletes.
	savedUnavailable bool
	failSavedDelete  bool

	// deniedCaps names the channel permissions Doctor reports missing:
	// "upload", "delete", "edit", "invite".
	deniedCaps map[string]bool
	failDoctor bool

	// rangeReads records every ReadMediaRange call, in call order.
	rangeReads []MediaRangeRead
	// rangeLogPath, when set, receives a JSON line as each ReadMediaRange
	// call starts and another as it returns (TD_FAKE_RANGE_LOG).
	rangeLogPath string
	rangeLogMu   sync.Mutex
}

// New creates a fake client.
func New() *Client {
	return &Client{
		channels:      make(map[int64]*telegram.Channel),
		forumTopics:   make(map[int64]map[int]telegram.ForumTopic),
		messages:      make(map[int64][]telegram.Message),
		discussion:    make(map[int64]int64),
		threadRoots:   make(map[int64]int64),
		nextID:        1,
		nextChID:      1000,
		nextGroupedID: 5000,
		code:          "12345",
	}
}

func (c *Client) SetCredentials(code, password string) {
	c.code = code
	c.password = password
}

func (c *Client) SetFailCode(v bool) { c.failCode = v }

// SetFailUpload makes UploadMedia fail (test hook).
func (c *Client) SetFailUpload(v bool) { c.failUpload = v }

// SetFailReply makes SendTextReply fail (test hook).
func (c *Client) SetFailReply(v bool) { c.failReply = v }

// SetFailDelete makes DeleteMessage fail (test hook).
func (c *Client) SetFailDelete(v bool) { c.failDelete = v }

// SetFailDeleteAfterFirst lets the next DeleteMessage succeed, then fails.
func (c *Client) SetFailDeleteAfterFirst(v bool) {
	c.failDeleteAfterOne = v
	c.deleteCalls = 0
}

// SetFailEditText makes EditText fail (test hook).
func (c *Client) SetFailEditText(v bool) { c.failEditText = v }

// SetDenyPermissions makes mutating calls return PermissionDeniedError (test hook).
func (c *Client) SetDenyPermissions(v bool) { c.denyPerms = v }

// SetPartSize overrides the simulated resumable-upload part size in bytes.
func (c *Client) SetPartSize(n int) { c.partSize = n }

// SetResumableThreshold lowers the size above which uploads take the
// simulated resumable path (tests only).
func (c *Client) SetResumableThreshold(n int) { c.resumableThreshold = n }

// SetTransferDelay makes each resumable upload part and each media download
// take d (test hook).
func (c *Client) SetTransferDelay(d time.Duration) { c.transferDelay = d }

// SetFailUploadAfterParts fails a resumable upload once n parts are confirmed.
func (c *Client) SetFailUploadAfterParts(n int) { c.failUploadAfterParts = n }

// PartSubmissions reports how many upload parts were submitted since the last
// reset. Tests use it to assert confirmed parts are not re-sent on resume.
func (c *Client) PartSubmissions() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.partSubmissions
}

// ResetPartSubmissions zeroes the part submission counter.
func (c *Client) ResetPartSubmissions() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.partSubmissions = 0
}

// SetTruncateHistory makes history reads return only the newest n messages
// and report the read as incomplete (simulates a Telegram pagination quirk).
func (c *Client) SetTruncateHistory(n int) { c.truncateHistory = n }

func (c *Client) Login(ctx context.Context, apiID int64, apiHash, phone string, codeFn telegram.CodeFunc, passwordFn telegram.PasswordFunc, opts telegram.LoginOptions) (*telegram.LoginResult, error) {
	if apiID == 0 || apiHash == "" || phone == "" {
		return nil, &telegram.AuthRequiredError{}
	}
	c.mu.Lock()
	if c.loggedIn {
		user := *c.user
		c.mu.Unlock()
		return &telegram.LoginResult{User: user, AlreadyAuthorized: true}, nil
	}
	floodWait := c.loginFloodWait
	c.mu.Unlock()
	if floodWait > 0 {
		return nil, &telegram.FloodWaitError{Seconds: floodWait}
	}
	code, err := codeFn(telegram.CodePrompt{Attempt: 1})
	if err != nil {
		return nil, err
	}
	if c.failCode || code != c.code {
		return nil, &telegram.CodeInvalidError{Attempts: 1}
	}
	if c.password != "" {
		pw, err := passwordFn()
		if err != nil {
			return nil, err
		}
		if pw != c.password {
			return nil, &telegram.PasswordInvalidError{}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loggedIn = true
	c.user = &telegram.User{ID: 42, Phone: phone, DisplayName: "Test User"}
	c.save()
	return &telegram.LoginResult{User: *c.user}, nil
}

func (c *Client) Status(ctx context.Context) (*telegram.User, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loggedIn {
		return nil, false, nil
	}
	return c.user, true, nil
}

func (c *Client) Logout(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loggedIn = false
	c.user = nil
	c.save()
	return nil
}

func (c *Client) CreateChannel(ctx context.Context, title string) (*telegram.Channel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loggedIn {
		return nil, &telegram.AuthRequiredError{}
	}
	c.nextChID++
	ch := &telegram.Channel{ID: c.nextChID, Title: title, InviteLink: fmt.Sprintf("https://t.me/+fake%d", c.nextChID)}
	c.channels[ch.ID] = ch
	c.save()
	return ch, nil
}

func (c *Client) ResolveChannel(ctx context.Context, titleOrID string) (*telegram.Channel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	titleOrID = strings.TrimSpace(titleOrID)
	if id, err := strconv.ParseInt(strings.TrimPrefix(titleOrID, "-100"), 10, 64); err == nil {
		if ch, ok := c.channels[id]; ok {
			return ch, nil
		}
		titleOrID = strconv.FormatInt(id, 10)
	}
	driveTitle := titleOrID
	if !strings.Contains(strings.ToLower(driveTitle), "[td]") {
		driveTitle += " [TD]"
	}
	var found *telegram.Channel
	for _, ch := range c.channels {
		if strings.EqualFold(strings.TrimSpace(ch.Title), titleOrID) || ch.Title == driveTitle {
			if found != nil {
				return nil, apperr.New(apperr.ErrUsage, "channel title is ambiguous; use the Telegram ID from td channels list")
			}
			found = ch
		}
	}
	if found != nil {
		return found, nil
	}
	return nil, apperr.New(apperr.ErrChannelNotFound, "channel not found")
}

func (c *Client) ListChannels(ctx context.Context, opts telegram.ListChannelsOptions) ([]telegram.Channel, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loggedIn {
		return nil, &telegram.AuthRequiredError{}
	}
	groups := map[int64]bool{}
	for _, gid := range c.discussion {
		groups[gid] = true
	}
	var out []telegram.Channel
	for _, ch := range c.channels {
		if groups[ch.ID] {
			continue
		}
		if !opts.OnlyDrive || strings.Contains(ch.Title, "[TD]") {
			out = append(out, *ch)
		}
	}
	return out, nil
}

func (c *Client) GetInviteLink(ctx context.Context, channelID int64) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.channels[channelID]
	if !ok {
		return "", fmt.Errorf("channel not found")
	}
	return ch.InviteLink, nil
}

func (c *Client) UploadMedia(ctx context.Context, req telegram.UploadRequest) (*telegram.UploadResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loggedIn {
		return nil, &telegram.AuthRequiredError{}
	}
	if c.denyPerms {
		return nil, &telegram.PermissionDeniedError{}
	}
	if c.failUpload {
		return nil, fmt.Errorf("upload failed")
	}
	if req.Size > 4*1024*1024*1024 {
		return nil, &telegram.FileTooLargeError{}
	}
	switch req.Kind {
	case telegram.KindNone, telegram.KindDocument, telegram.KindPhoto, telegram.KindVideo, telegram.KindAudio:
	default:
		return nil, fmt.Errorf("unsupported media kind %q", req.Kind)
	}
	threshold := c.resumableThreshold
	if threshold <= 0 {
		threshold = telegram.ResumableBigFileBytes
	}
	topic, err := c.writableTopic(ctx, req.ChannelID)
	if err != nil {
		return nil, err
	}
	data, err := c.uploadData(ctx, req, threshold)
	if err != nil {
		return nil, err
	}
	id := c.nextID
	c.nextID++
	kind := req.Kind
	if kind == telegram.KindNone {
		kind = telegram.KindDocument
	}
	msg := telegram.Message{
		TopicID:         topic,
		ID:              id,
		Caption:         req.Caption,
		CaptionEntities: append([]telegram.MessageEntity(nil), req.CaptionEntities...),
		FileSize:        req.Size,
		Kind:            kind,
		Data:            data,
		Video:           req.Video,
		Audio:           req.Audio,
		Thumb:           req.Thumb,
		VideoCover:      req.VideoCover,
	}
	if kind == telegram.KindPhoto {
		// Native photos carry no filename; Telegram reports them as JPEG.
		msg.MIME = "image/jpeg"
	} else {
		msg.FileName = req.FileName
		msg.MIME = req.MIME
	}
	c.messages[req.ChannelID] = append(c.messages[req.ChannelID], msg)
	c.save()
	return &telegram.UploadResult{MessageID: id}, nil
}

// uploadData transfers one request's bytes through the resumable or plain
// path. Callers hold c.mu.
func (c *Client) uploadData(ctx context.Context, req telegram.UploadRequest, threshold int) ([]byte, error) {
	if req.ResumableKey != "" && req.ResumableStore != nil && req.Size > int64(threshold) {
		return c.uploadResumable(ctx, req)
	}
	if req.Reader == nil {
		return nil, fmt.Errorf("upload requires a reader or a resumable path")
	}
	return io.ReadAll(req.Reader)
}

// UploadMediaGroup sends the requests as one native media group. The fake
// models Telegram's observable behavior: one shared GroupedID, the caption
// honored only on the first member, one result per request in order.
func (c *Client) UploadMediaGroup(ctx context.Context, reqs []telegram.UploadRequest) ([]telegram.UploadResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loggedIn {
		return nil, &telegram.AuthRequiredError{}
	}
	if c.denyPerms {
		return nil, &telegram.PermissionDeniedError{}
	}
	if c.failUpload {
		return nil, fmt.Errorf("upload failed")
	}
	if len(reqs) == 0 || len(reqs) > telegram.MaxMediaGroupMembers {
		return nil, fmt.Errorf("media group holds 1..%d members, got %d", telegram.MaxMediaGroupMembers, len(reqs))
	}
	kind := reqs[0].Kind
	if kind == telegram.KindNone {
		kind = telegram.KindDocument
	}
	channelID := reqs[0].ChannelID
	topic, err := c.writableTopic(ctx, channelID)
	if err != nil {
		return nil, err
	}
	for i, req := range reqs {
		memberKind := req.Kind
		if memberKind == telegram.KindNone {
			memberKind = telegram.KindDocument
		}
		switch memberKind {
		case telegram.KindDocument, telegram.KindPhoto, telegram.KindVideo, telegram.KindAudio:
		default:
			return nil, fmt.Errorf("unsupported media kind %q", req.Kind)
		}
		if req.ChannelID != channelID || memberKind != kind {
			return nil, fmt.Errorf("member %d breaks group uniformity (channel %d vs %d, kind %q vs %q)", i, req.ChannelID, channelID, memberKind, kind)
		}
		if req.Size > 4*1024*1024*1024 {
			return nil, &telegram.FileTooLargeError{}
		}
	}
	threshold := c.resumableThreshold
	if threshold <= 0 {
		threshold = telegram.ResumableBigFileBytes
	}
	// Transfer every member's bytes before recording anything: sendMultiMedia
	// is one RPC, so a member failure leaves no partial group behind.
	datas := make([][]byte, len(reqs))
	for i, req := range reqs {
		data, err := c.uploadData(ctx, req, threshold)
		if err != nil {
			return nil, err
		}
		datas[i] = data
	}
	c.nextGroupedID++
	gid := c.nextGroupedID
	out := make([]telegram.UploadResult, 0, len(reqs))
	for i, req := range reqs {
		id := c.nextID
		c.nextID++
		msg := telegram.Message{
			TopicID: topic, ID: id, GroupedID: gid, FileSize: req.Size, Kind: kind,
			Data: datas[i], Video: req.Video, Audio: req.Audio, Thumb: req.Thumb,
		}
		if i == 0 {
			msg.Caption = req.Caption
			msg.CaptionEntities = append([]telegram.MessageEntity(nil), req.CaptionEntities...)
		}
		if kind == telegram.KindPhoto {
			// Native photos carry no filename; Telegram reports them as JPEG.
			msg.MIME = "image/jpeg"
		} else {
			msg.FileName = req.FileName
			msg.MIME = req.MIME
		}
		c.messages[channelID] = append(c.messages[channelID], msg)
		out = append(out, telegram.UploadResult{MessageID: id, GroupedID: gid})
	}
	c.save()
	return out, nil
}

// uploadResumable simulates Telegram's saveBigFilePart protocol: parts are
// confirmed one at a time against the persisted state, only unconfirmed parts
// are submitted on retry, and an injected failure keeps the state for resume.
// Callers hold c.mu.
func (c *Client) uploadResumable(ctx context.Context, req telegram.UploadRequest) ([]byte, error) {
	var data []byte
	var err error
	switch {
	case req.Reader != nil:
		data, err = io.ReadAll(req.Reader)
	case req.Path != "":
		data, err = os.ReadFile(req.Path)
	default:
		return nil, fmt.Errorf("upload requires a reader or a local path")
	}
	if err != nil {
		return nil, err
	}
	partSize := c.partSize
	if partSize <= 0 {
		partSize = req.PartSize
	}
	if partSize <= 0 {
		partSize = 128 * 1024
	}
	totalParts := (len(data) + partSize - 1) / partSize

	state, err := req.ResumableStore.LoadUploadState(ctx, req.ResumableKey)
	if err != nil {
		state = nil
	}
	if state != nil && (state.TotalBytes != req.Size || state.TotalParts != totalParts ||
		(req.ContentHash != "" && state.ContentHash != req.ContentHash)) {
		state = nil
	}
	if state == nil {
		state = &telegram.UploadState{
			FileID:      int64(time.Now().UnixNano()),
			PartSize:    partSize,
			TotalParts:  totalParts,
			TotalBytes:  req.Size,
			ContentHash: req.ContentHash,
		}
	}
	confirmed := map[int]bool{}
	for _, p := range state.ConfirmedParts {
		confirmed[p] = true
	}
	confirmedCount := len(confirmed)
	for i := range totalParts {
		if confirmed[i] {
			continue
		}
		c.partSubmissions++
		if c.failUploadAfterParts > 0 && confirmedCount >= c.failUploadAfterParts {
			// Interrupt: persist what is confirmed so far, then fail. The knob
			// fires once so a retry can get through.
			c.failUploadAfterParts = 0
			saveErr := c.saveUploadState(ctx, req, state, confirmed)
			if saveErr != nil {
				return nil, saveErr
			}
			return nil, fmt.Errorf("upload interrupted after %d confirmed parts", confirmedCount)
		}
		if err := c.transfer(ctx); err != nil {
			return nil, err
		}
		confirmed[i] = true
		confirmedCount++
		if err := c.saveUploadState(ctx, req, state, confirmed); err != nil {
			return nil, err
		}
		if req.Progress != nil {
			uploaded := int64(min((i+1)*partSize, len(data)))
			if err := req.Progress(ctx, telegram.UploadProgressState{
				FileName: req.FileName,
				Part:     i,
				PartSize: partSize,
				Uploaded: uploaded,
				Total:    req.Size,
			}); err != nil {
				return nil, err
			}
		}
	}
	if err := req.ResumableStore.DeleteUploadState(ctx, req.ResumableKey); err != nil {
		return nil, err
	}
	return data, nil
}

// transfer models one part or download RPC: it fails once ctx is cancelled,
// as a real request would, and takes transferDelay.
func (c *Client) transfer(ctx context.Context) error {
	return waitTransfer(ctx, c.transferDelay)
}

func waitTransfer(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if delay <= 0 {
		return nil
	}
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) saveUploadState(ctx context.Context, req telegram.UploadRequest, state *telegram.UploadState, confirmed map[int]bool) error {
	parts := make([]int, 0, len(confirmed))
	for p := range confirmed {
		parts = append(parts, p)
	}
	sort.Ints(parts)
	st := *state
	st.ConfirmedParts = parts
	st.ConfirmedBytes = int64(len(parts)) * int64(state.PartSize)
	return req.ResumableStore.SaveUploadState(ctx, req.ResumableKey, &st)
}

func (c *Client) SendTextReply(ctx context.Context, channelID int64, replyTo int, text string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	topic, err := c.writableTopic(ctx, channelID)
	if err != nil {
		return 0, err
	}
	if err := c.topicTarget(ctx, channelID, replyTo); err != nil {
		return 0, err
	}
	if c.failReply {
		return 0, fmt.Errorf("reply failed")
	}
	id := c.nextID
	c.nextID++
	rt := replyTo
	c.messages[channelID] = append(c.messages[channelID], telegram.Message{TopicID: topic, ID: id, Text: text, ReplyTo: &rt})
	c.save()
	return id, nil
}

func (c *Client) EditCaption(ctx context.Context, channelID int64, messageID int, caption string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.topicTarget(ctx, channelID, messageID); err != nil {
		return err
	}
	if c.denyPerms {
		return &telegram.PermissionDeniedError{}
	}
	for i, m := range c.messages[channelID] {
		if m.ID == messageID {
			if m.NotEditable {
				return &telegram.MessageNotEditableError{}
			}
			c.messages[channelID][i].Caption = caption
			c.save()
			return nil
		}
	}
	return &telegram.MessageNotFoundError{}
}

func (c *Client) EditText(ctx context.Context, channelID int64, messageID int, text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.topicTarget(ctx, channelID, messageID); err != nil {
		return err
	}
	if c.failEditText {
		return fmt.Errorf("edit text failed")
	}
	for i, m := range c.messages[channelID] {
		if m.ID == messageID {
			c.messages[channelID][i].Text = text
			c.save()
			return nil
		}
	}
	return &telegram.MessageNotFoundError{}
}

func (c *Client) DeleteMessage(ctx context.Context, channelID int64, messageID int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.topicTarget(ctx, channelID, messageID); err != nil {
		return err
	}
	if c.denyPerms {
		return &telegram.PermissionDeniedError{}
	}
	c.deleteCalls++
	if c.failDelete || (c.failDeleteAfterOne && c.deleteCalls > 1) {
		return fmt.Errorf("delete failed")
	}
	msgs := c.messages[channelID]
	for i, m := range msgs {
		if m.ID == messageID {
			c.messages[channelID] = append(msgs[:i], msgs[i+1:]...)
			c.save()
			return nil
		}
	}
	return &telegram.MessageNotFoundError{}
}

func (c *Client) DownloadMedia(ctx context.Context, channelID int64, messageID int, dst io.Writer) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.topicTarget(ctx, channelID, messageID); err != nil {
		return err
	}
	if c.mediaFloodWait > 0 {
		return &telegram.FloodWaitError{Seconds: c.mediaFloodWait}
	}
	for _, m := range c.messages[channelID] {
		if m.ID != messageID {
			continue
		}
		if err := c.transfer(ctx); err != nil {
			return err
		}
		if len(m.Data) > 0 {
			_, err := dst.Write(m.Data)
			return err
		}
		if m.Kind == telegram.KindText || m.Text != "" {
			body := m.Text
			if body == "" {
				body = m.Caption
			}
			_, err := dst.Write([]byte(body))
			return err
		}
		return fmt.Errorf("message has no downloadable content")
	}
	return &telegram.MessageNotFoundError{}
}

// MediaRangeRead is one recorded ReadMediaRange call.
type MediaRangeRead struct {
	ChannelID      int64
	MessageID      int
	Offset, Length int64
}

// MediaRangeReads returns every ReadMediaRange call so far, including
// metadata-only (zero-length) and rejected ones, in call order.
func (c *Client) MediaRangeReads() []MediaRangeRead {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]MediaRangeRead(nil), c.rangeReads...)
}

// ReadMediaRange serves exact intervals of a message's stored Data. As in the
// real adapter, documents and videos are seekable with their exact size;
// native photos and text messages are not. The mutex is released before the
// simulated transfer delay so concurrent range reads overlap.
func (c *Client) ReadMediaRange(ctx context.Context, channelID int64, messageID int, offset, length int64, dst io.Writer) (info telegram.MediaInfo, err error) {
	read := MediaRangeRead{ChannelID: channelID, MessageID: messageID, Offset: offset, Length: length}
	c.logRange("start", read, nil)
	defer func() { c.logRange("done", read, err) }()
	return c.readMediaRange(ctx, channelID, messageID, offset, length, dst)
}

// logRange appends one TD_FAKE_RANGE_LOG line, best effort.
func (c *Client) logRange(event string, r MediaRangeRead, err error) {
	if c.rangeLogPath == "" {
		return
	}
	line := struct {
		Event     string `json:"event"`
		ChannelID int64  `json:"channel_id"`
		MessageID int    `json:"message_id"`
		Offset    int64  `json:"offset"`
		Length    int64  `json:"length"`
		Error     string `json:"error,omitempty"`
	}{Event: event, ChannelID: r.ChannelID, MessageID: r.MessageID, Offset: r.Offset, Length: r.Length}
	if err != nil {
		line.Error = err.Error()
	}
	b, mErr := json.Marshal(line)
	if mErr != nil {
		return
	}
	c.rangeLogMu.Lock()
	defer c.rangeLogMu.Unlock()
	f, oErr := os.OpenFile(c.rangeLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if oErr != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

func (c *Client) readMediaRange(ctx context.Context, channelID int64, messageID int, offset, length int64, dst io.Writer) (telegram.MediaInfo, error) {
	c.mu.Lock()
	if err := c.topicTarget(ctx, channelID, messageID); err != nil {
		c.mu.Unlock()
		return telegram.MediaInfo{Size: -1}, err
	}
	c.rangeReads = append(c.rangeReads, MediaRangeRead{ChannelID: channelID, MessageID: messageID, Offset: offset, Length: length})
	delay := c.transferDelay
	floodWait := c.mediaFloodWait
	var (
		data        []byte
		info        telegram.MediaInfo
		found, body bool
	)
	for _, m := range c.messages[channelID] {
		if m.ID != messageID {
			continue
		}
		found = true
		data = m.Data
		info, body = fakeMediaInfo(m)
		break
	}
	c.mu.Unlock()
	if !found {
		return telegram.MediaInfo{Size: -1}, &telegram.MessageNotFoundError{}
	}
	if !body {
		return info, fmt.Errorf("message has no downloadable content")
	}
	if err := telegram.CheckMediaRange(info, offset, length); err != nil {
		return info, err
	}
	if length == 0 {
		return info, nil
	}
	if floodWait > 0 {
		return info, &telegram.FloodWaitError{Seconds: floodWait}
	}
	if err := waitTransfer(ctx, delay); err != nil {
		return info, err
	}
	_, err := dst.Write(data[offset : offset+length])
	return info, err
}

// fakeMediaInfo describes m's representation; ok is false when m has no
// downloadable body, as DownloadMedia reports.
func fakeMediaInfo(m telegram.Message) (info telegram.MediaInfo, ok bool) {
	switch {
	case m.Kind == telegram.KindPhoto:
		return telegram.MediaInfo{Size: -1, MIME: "image/jpeg"}, true
	case len(m.Data) > 0:
		return telegram.MediaInfo{Size: int64(len(m.Data)), Seekable: true, MIME: m.MIME}, true
	case m.Kind == telegram.KindText || m.Text != "":
		return telegram.MediaInfo{Size: -1, MIME: "text/plain; charset=utf-8"}, true
	}
	return telegram.MediaInfo{Size: -1}, false
}

func (c *Client) GetMessage(ctx context.Context, channelID int64, messageID int) (telegram.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.topicTarget(ctx, channelID, messageID); err != nil {
		return telegram.Message{}, err
	}
	for _, m := range c.messages[channelID] {
		if m.ID == messageID {
			return m, nil
		}
	}
	return telegram.Message{}, &telegram.MessageNotFoundError{}
}

// AddMessage injects a pre-built message (test hook for photos/text/unmanaged docs).
func (c *Client) AddMessage(channelID int64, msg telegram.Message) telegram.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	if msg.ID == 0 {
		msg.ID = c.nextID
		c.nextID++
	} else if msg.ID >= c.nextID {
		c.nextID = msg.ID + 1
	}
	c.messages[channelID] = append(c.messages[channelID], msg)
	c.save()
	return msg
}

func (c *Client) Doctor(ctx context.Context, channelID int64) (*telegram.Capabilities, error) {
	if c.failDoctor {
		return nil, fmt.Errorf("fake capability probe failed")
	}
	return &telegram.Capabilities{
		AuthOK:           c.loggedIn,
		ChannelOK:        true,
		UploadOK:         !c.deniedCaps["upload"],
		DeleteOK:         !c.deniedCaps["delete"],
		InviteLinkOK:     !c.deniedCaps["invite"],
		EditOldCaptionOK: !c.deniedCaps["edit"],
		DiscussionOK:     c.discussion[channelID] != 0,
		SavedHistoryOK:   !c.savedUnavailable,
		SavedDeleteOK:    !c.savedUnavailable && !c.failSavedDelete,
		MaxUploadBytes:   2147483648,
		CheckedAt:        time.Now().UTC(),
	}, nil
}

// historyLocked returns messages newer than afterID, newest-first, applying
// the truncation knob. Callers hold c.mu.
func (c *Client) historyLocked(channelID int64, afterID, limit int) ([]telegram.Message, bool) {
	var newer []telegram.Message
	for _, m := range c.messages[channelID] {
		if m.ID > afterID {
			newer = append(newer, m)
		}
	}
	// Contract: newest-first, matching messages.getHistory.
	sort.Slice(newer, func(i, j int) bool { return newer[i].ID > newer[j].ID })
	complete := true
	if c.truncateHistory > 0 && len(newer) > c.truncateHistory {
		newer = newer[:c.truncateHistory]
		complete = false
	}
	if limit > 0 && len(newer) > limit {
		newer = newer[:limit]
	}
	return newer, complete
}

func (c *Client) History(ctx context.Context, channelID int64, afterID, limit int) ([]telegram.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	topic, err := telegram.ForumTopicID(ctx, channelID)
	if err != nil {
		return nil, err
	}
	raw, _ := c.historyLocked(channelID, afterID, 0)
	var out []telegram.Message
	for _, m := range raw {
		if telegram.InForumTopic(m, topic) {
			out = append(out, m)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (c *Client) StreamHistory(ctx context.Context, channelID int64, afterID int, fn func(telegram.Message) error) (telegram.HistoryMeta, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	topic, err := telegram.ForumTopicID(ctx, channelID)
	if err != nil {
		return telegram.HistoryMeta{}, err
	}
	msgs, complete := c.historyLocked(channelID, afterID, 0)
	meta := telegram.HistoryMeta{Complete: complete}
	for _, m := range msgs {
		if meta.OldestID == 0 || m.ID < meta.OldestID {
			meta.OldestID = m.ID
		}
		if !telegram.InForumTopic(m, topic) {
			continue
		}
		if err := fn(m); err != nil {
			return telegram.HistoryMeta{}, err
		}
	}
	return meta, nil
}

// Messages returns all messages for a channel in chronological order (test helper).
func (c *Client) Messages(channelID int64) []telegram.Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]telegram.Message(nil), c.messages[channelID]...)
}

// SetNotEditable marks a message as not editable.
func (c *Client) SetNotEditable(channelID int64, messageID int, v bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, m := range c.messages[channelID] {
		if m.ID == messageID {
			c.messages[channelID][i].NotEditable = v
		}
	}
}
