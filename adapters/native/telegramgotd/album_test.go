package telegramgotd

import (
	"testing"

	"github.com/gotd/td/tg"
	tgtelegram "github.com/thedavidweng/tg-drive/core/telegram"
)

// TestBuildAlbumInputMedia pins the sendMultiMedia input mapping: photo kind
// → uploaded photo, video kind → document with filename + video attributes,
// document kind → document with filename, thumbs attached to documents only.
func TestBuildAlbumInputMedia(t *testing.T) {
	file := &tg.InputFile{ID: 7, Parts: 1}
	thumb := &tg.InputFile{ID: 8, Parts: 1}

	photo := buildAlbumInputMedia(file, nil, tgtelegram.UploadRequest{Kind: tgtelegram.KindPhoto})
	if _, ok := photo.(*tg.InputMediaUploadedPhoto); !ok {
		t.Fatalf("photo kind produced %T", photo)
	}

	doc := buildAlbumInputMedia(file, thumb, tgtelegram.UploadRequest{
		Kind: tgtelegram.KindVideo, FileName: "scene.mp4", MIME: "video/mp4",
		Video: &tgtelegram.VideoAttributes{DurationSeconds: 12, Width: 640, Height: 360, SupportsStreaming: true},
	})
	uploadedDoc, ok := doc.(*tg.InputMediaUploadedDocument)
	if !ok {
		t.Fatalf("video kind produced %T", doc)
	}
	if uploadedDoc.MimeType != "video/mp4" {
		t.Fatalf("mime = %q", uploadedDoc.MimeType)
	}
	if uploadedDoc.Thumb == nil {
		t.Fatal("thumb not attached")
	}
	var filename *tg.DocumentAttributeFilename
	var videoAttr *tg.DocumentAttributeVideo
	for _, attr := range uploadedDoc.Attributes {
		switch a := attr.(type) {
		case *tg.DocumentAttributeFilename:
			filename = a
		case *tg.DocumentAttributeVideo:
			videoAttr = a
		}
	}
	if filename == nil || filename.FileName != "scene.mp4" {
		t.Fatalf("filename attribute = %+v", filename)
	}
	if videoAttr == nil || videoAttr.Duration != 12 || videoAttr.W != 640 || videoAttr.H != 360 || !videoAttr.SupportsStreaming {
		t.Fatalf("video attribute = %+v", videoAttr)
	}

	plain := buildAlbumInputMedia(file, thumb, tgtelegram.UploadRequest{
		Kind: tgtelegram.KindDocument, FileName: "note.txt", MIME: "text/plain",
	})
	plainDoc := plain.(*tg.InputMediaUploadedDocument)
	if plainDoc.Thumb != thumb || len(plainDoc.Attributes) != 1 {
		t.Fatalf("document must keep the thumb and only the filename attribute, got %+v / thumb %v", plainDoc.Attributes, plainDoc.Thumb)
	}

	// Photos ignore thumbs outright (service validation rejects them anyway).
	noThumbPhoto := buildAlbumInputMedia(file, thumb, tgtelegram.UploadRequest{Kind: tgtelegram.KindPhoto})
	photoMedia := noThumbPhoto.(*tg.InputMediaUploadedPhoto)
	if photoMedia.File != file {
		t.Fatalf("photo media file = %+v", photoMedia.File)
	}

	audio := buildAlbumInputMedia(file, thumb, tgtelegram.UploadRequest{
		Kind: tgtelegram.KindAudio, FileName: "song.flac", MIME: "audio/flac",
		Audio: &tgtelegram.AudioAttributes{DurationSeconds: 245, Title: "Song", Performer: "Band"},
	})
	audioDoc, ok := audio.(*tg.InputMediaUploadedDocument)
	if !ok {
		t.Fatalf("audio kind produced %T", audio)
	}
	var audioAttr *tg.DocumentAttributeAudio
	for _, attr := range audioDoc.Attributes {
		if a, ok := attr.(*tg.DocumentAttributeAudio); ok {
			audioAttr = a
		}
	}
	if audioAttr == nil || audioAttr.Duration != 245 || audioAttr.Title != "Song" || audioAttr.Performer != "Band" {
		t.Fatalf("audio attribute = %+v", audioAttr)
	}

	cover := &tg.InputPhoto{ID: 99, AccessHash: 100, FileReference: []byte("cref")}
	singleVid := buildSingleInputMedia(file, thumb, cover, tgtelegram.UploadRequest{
		Kind: tgtelegram.KindVideo, FileName: "film.mp4", MIME: "video/mp4",
		Video: &tgtelegram.VideoAttributes{DurationSeconds: 60, Width: 1920, Height: 1080, SupportsStreaming: true},
	})
	singleDoc, ok := singleVid.(*tg.InputMediaUploadedDocument)
	if !ok {
		t.Fatalf("single video produced %T", singleVid)
	}
	if gotCover, ok := singleDoc.GetVideoCover(); !ok || gotCover != cover {
		t.Fatalf("video cover = %+v (ok=%v), want %+v", gotCover, ok, cover)
	}

	tgEnts := toTGEntities([]tgtelegram.MessageEntity{
		{Type: tgtelegram.EntityBold, Offset: 0, Length: 4},
		{Type: tgtelegram.EntityItalic, Offset: 4, Length: 2},
		{Type: tgtelegram.EntityCode, Offset: 6, Length: 3},
		{Type: tgtelegram.EntityBlockquote, Offset: 10, Length: 20, Collapsed: true},
	})
	if len(tgEnts) != 4 {
		t.Fatalf("entities len = %d, want 4", len(tgEnts))
	}
	bq, ok := tgEnts[3].(*tg.MessageEntityBlockquote)
	if !ok || !bq.Collapsed || bq.Offset != 10 || bq.Length != 20 {
		t.Fatalf("blockquote entity = %+v", tgEnts[3])
	}
}

func mediaGroupUpdates(ids ...int) *tg.Updates {
	upd := &tg.Updates{}
	for _, id := range ids {
		msg := &tg.Message{ID: id}
		msg.SetGroupedID(4242)
		upd.Updates = append(upd.Updates, &tg.UpdateNewChannelMessage{Message: msg})
	}
	return upd
}

// TestExtractMediaGroupResults covers id ordering, grouped-id extraction, and
// the mismatch guards.
func TestExtractMediaGroupResults(t *testing.T) {
	// Out-of-order updates normalize to ascending message ids.
	res, err := extractMediaGroupResults(mediaGroupUpdates(31, 30, 32), 3)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{30, 31, 32} {
		if res[i].MessageID != want || res[i].GroupedID != 4242 {
			t.Fatalf("res[%d] = %+v", i, res[i])
		}
	}

	if _, err := extractMediaGroupResults(mediaGroupUpdates(30, 31), 3); err == nil {
		t.Fatal("missing member must error")
	}

	bad := mediaGroupUpdates(30, 31)
	bad.Updates = append(bad.Updates, &tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 32}})
	if _, err := extractMediaGroupResults(bad, 3); err == nil {
		t.Fatal("member without grouped id must error")
	}
}

// TestMediaReference pins the two-phase album contract: the MessageMedia
// returned by messages.uploadMedia becomes a referencing inputMedia
// constructor carrying id, access hash, and file reference.
func TestMediaReference(t *testing.T) {
	photo := &tg.Photo{ID: 11, AccessHash: 22, FileReference: []byte("ref")}
	ref, err := mediaReference(&tg.MessageMediaPhoto{Photo: photo})
	if err != nil {
		t.Fatal(err)
	}
	pm, ok := ref.(*tg.InputMediaPhoto)
	if !ok {
		t.Fatalf("photo media reference = %T", ref)
	}
	inPhoto, ok := pm.ID.(*tg.InputPhoto)
	if !ok || inPhoto.ID != 11 || inPhoto.AccessHash != 22 || string(inPhoto.FileReference) != "ref" {
		t.Fatalf("photo input = %+v", pm.ID)
	}

	doc := &tg.Document{ID: 33, AccessHash: 44, FileReference: []byte("dref")}
	dref, err := mediaReference(&tg.MessageMediaDocument{Document: doc})
	if err != nil {
		t.Fatal(err)
	}
	dm, ok := dref.(*tg.InputMediaDocument)
	if !ok {
		t.Fatalf("document media reference = %T", dref)
	}
	inDoc, ok := dm.ID.(*tg.InputDocument)
	if !ok || inDoc.ID != 33 || inDoc.AccessHash != 44 || string(inDoc.FileReference) != "dref" {
		t.Fatalf("document input = %+v", dm.ID)
	}

	for _, bad := range []tg.MessageMediaClass{
		&tg.MessageMediaEmpty{},
		&tg.MessageMediaPhoto{Photo: &tg.PhotoEmpty{}},
	} {
		if _, err := mediaReference(bad); err == nil {
			t.Fatalf("%T must error", bad)
		}
	}
}
