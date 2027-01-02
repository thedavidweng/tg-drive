package mediaprobe

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"path"
	"sort"
	"strings"

	"github.com/thedavidweng/tg-drive/core/telegram"
)

func probeBook(filePath, ext string, res *Result) {
	res.DeliveryKind = telegram.KindDocument
	res.Codec = strings.TrimPrefix(ext, ".")

	switch ext {
	case ".epub":
		if thumb, title, author, ok := extractEPUBCover(filePath); ok {
			res.Title = title
			res.Performer = author
			if len(thumb) > 0 {
				res.Thumb = thumb
				res.ThumbSource = "embedded"
				return
			}
		}
	case ".cbz":
		if thumb, ok := extractCBZCover(filePath); ok && len(thumb) > 0 {
			res.Thumb = thumb
			res.ThumbSource = "embedded"
			return
		}
	}

	if thumb, _, src := findSiblingCover(filePath, false); len(thumb) > 0 {
		res.Thumb = thumb
		res.ThumbSource = src
	}
}

type epubContainer struct {
	Rootfiles []struct {
		FullPath string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

type epubPackage struct {
	Metadata struct {
		Titles   []string `xml:"title"`
		Creators []string `xml:"creator"`
		Metas    []struct {
			Name    string `xml:"name,attr"`
			Content string `xml:"content,attr"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest struct {
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			MediaType  string `xml:"media-type,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"item"`
	} `xml:"manifest"`
}

func extractEPUBCover(filePath string) (thumb []byte, title, author string, ok bool) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, "", "", false
	}
	defer func() { _ = zr.Close() }()

	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[path.Clean(f.Name)] = f
	}

	containerFile := files["META-INF/container.xml"]
	if containerFile == nil {
		return nil, "", "", false
	}
	containerData, err := readZipFileLimited(containerFile, 1<<20)
	if err != nil {
		return nil, "", "", false
	}
	var container epubContainer
	if err := xml.Unmarshal(containerData, &container); err != nil || len(container.Rootfiles) == 0 {
		return nil, "", "", false
	}

	opfPath := path.Clean(container.Rootfiles[0].FullPath)
	opfFile := files[opfPath]
	if opfFile == nil {
		return nil, "", "", false
	}
	opfData, err := readZipFileLimited(opfFile, 4<<20)
	if err != nil {
		return nil, "", "", false
	}
	var pkg epubPackage
	if err := xml.Unmarshal(opfData, &pkg); err != nil {
		return nil, "", "", false
	}
	if len(pkg.Metadata.Titles) > 0 {
		title = strings.TrimSpace(pkg.Metadata.Titles[0])
	}
	if len(pkg.Metadata.Creators) > 0 {
		author = strings.TrimSpace(pkg.Metadata.Creators[0])
	}

	coverID := ""
	for _, m := range pkg.Metadata.Metas {
		if strings.EqualFold(m.Name, "cover") && m.Content != "" {
			coverID = m.Content
			break
		}
	}
	coverHref := ""
	for _, it := range pkg.Manifest.Items {
		if strings.Contains(" "+it.Properties+" ", " cover-image ") {
			coverHref = it.Href
			break
		}
	}
	if coverHref == "" && coverID != "" {
		for _, it := range pkg.Manifest.Items {
			if it.ID == coverID {
				coverHref = it.Href
				break
			}
		}
	}
	if coverHref == "" {
		for _, it := range pkg.Manifest.Items {
			if strings.HasPrefix(it.MediaType, "image/") &&
				(strings.Contains(strings.ToLower(it.ID), "cover") || strings.Contains(strings.ToLower(it.Href), "cover")) {
				coverHref = it.Href
				break
			}
		}
	}
	if coverHref == "" {
		return nil, title, author, true
	}

	opfDir := path.Dir(opfPath)
	coverPath := path.Clean(path.Join(opfDir, coverHref))
	if opfDir == "." {
		coverPath = path.Clean(coverHref)
	}
	coverFile := files[coverPath]
	if coverFile == nil {
		return nil, title, author, true
	}
	raw, err := readZipFileLimited(coverFile, maxEmbeddedImageReadBytes)
	if err != nil {
		return nil, title, author, true
	}
	thumb, err = encodeThumbBytes(raw)
	if err != nil {
		return nil, title, author, true
	}
	return thumb, title, author, true
}

func extractCBZCover(filePath string) ([]byte, bool) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, false
	}
	defer func() { _ = zr.Close() }()

	var pages []*zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := path.Clean(f.Name)
		if strings.HasPrefix(clean, "__MACOSX/") || strings.HasPrefix(path.Base(clean), "._") {
			continue
		}
		switch strings.ToLower(path.Ext(clean)) {
		case ".jpg", ".jpeg", ".png", ".gif":
			pages = append(pages, f)
		}
	}
	if len(pages) == 0 {
		return nil, false
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Name < pages[j].Name })
	for _, page := range pages {
		raw, err := readZipFileLimited(page, maxEmbeddedImageReadBytes)
		if err != nil {
			continue
		}
		if thumb, err := encodeThumbBytes(raw); err == nil && len(thumb) > 0 {
			return thumb, true
		}
	}
	return nil, false
}

func readZipFileLimited(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(io.LimitReader(rc, limit))
}
