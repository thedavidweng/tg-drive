package service

import (
	"context"
	"reflect"
	"testing"

	apperr "github.com/thedavidweng/tg-drive/core/errors"
)

func TestTreeSingleFileEmptyDirAndMissingRoot(t *testing.T) {
	app, tg := testApp(t)
	loginAndInit(t, app, tg)
	ctx := context.Background()
	local := writeLocal(t, "x")
	if _, err := app.UploadFile(ctx, local, "/solo.txt", ConflictFail, false, UploadOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Mkdir(ctx, "/empty"); err != nil {
		t.Fatal(err)
	}

	fileTree, err := app.Tree(ctx, "/solo.txt", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(fileTree) != 1 || fileTree[0].Path != "/solo.txt" || fileTree[0].Type != "file" {
		t.Fatalf("file tree = %+v", fileTree)
	}
	emptyTree, err := app.Tree(ctx, "/empty", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(emptyTree) != 0 {
		t.Fatalf("empty tree = %+v", emptyTree)
	}
	if _, err := app.Tree(ctx, "/missing", 0); appErrCode(t, err) != apperr.ErrRemoteNotFound {
		t.Fatalf("missing err = %v", err)
	}
}

func legacyTree(app *App, ctx context.Context, remotePath string, maxDepth int) ([]TreeNode, error) {
	entries, err := app.ListDir(ctx, remotePath)
	if err != nil {
		return nil, err
	}
	if maxDepth == 0 {
		maxDepth = 32
	}
	var nodes []TreeNode
	for _, e := range entries {
		node := TreeNode{Path: e.Path, Name: e.Name, Type: e.Type}
		if e.Type == "dir" && maxDepth > 1 {
			children, err := legacyTree(app, ctx, e.Path, maxDepth-1)
			if err != nil {
				return nil, err
			}
			node.Children = children
		}
		nodes = append(nodes, node)
	}
	return nodes, nil
}

func TestTreeMatchesRecursiveListDirShape(t *testing.T) {
	app, tg := testApp(t)
	loginAndInit(t, app, tg)
	ctx := context.Background()
	var channelID int64
	if err := app.DB.Raw().QueryRow(`select id from channels order by id limit 1`).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	dirs := []struct {
		path   string
		parent string
		name   string
	}{
		{"/root", "/", "root"},
		{"/root/empty", "/root", "empty"},
		{"/root/empty/nested", "/root/empty", "nested"},
		{"/root/unicodé", "/root", "unicode-slug"},
		{"/root/wild_%", "/root", "wild_%"},
	}
	for _, dir := range dirs {
		if _, err := app.DB.Raw().Exec(`insert into nodes(channel_id,canonical_path,parent_path,display_name,type,created_at,updated_at) values(?,?,?,?,'dir','now','now')`, channelID, dir.path, dir.parent, dir.name); err != nil {
			t.Fatal(err)
		}
	}
	files := []struct {
		path string
		name string
	}{
		{"/root/z.txt", "z.txt"},
		{"/root/a/file.txt", "file.txt"},
		{"/root/deep/inner/file.txt", "file.txt"},
		{"/root/empty/nested/file.txt", "file.txt"},
		{"/root/unicodé/file.txt", "file.txt"},
		{"/root/wild_%/file.txt", "file.txt"},
		{"/rootish/outside.txt", "outside.txt"},
	}
	for _, file := range files {
		if _, err := app.DB.Raw().Exec(`insert into files(channel_id,canonical_path,display_name,size,status,updated_at) values(?,?,?,128,'active','now')`, channelID, file.path, file.name); err != nil {
			t.Fatal(err)
		}
	}
	for _, root := range []string{"/", "/root", "/root/empty", "/root/deep", "/root/z.txt", "/root/unicodé", "/root/wild_%"} {
		for _, depth := range []int{0, 1, 2, 4} {
			got, err := app.Tree(ctx, root, depth)
			if err != nil {
				t.Fatalf("Tree(%q, %d): %v", root, depth, err)
			}
			want, err := legacyTree(app, ctx, root, depth)
			if err != nil {
				t.Fatalf("legacyTree(%q, %d): %v", root, depth, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Tree(%q, %d) = %+v, want %+v", root, depth, got, want)
			}
		}
	}
}

func TestTreeBuildsNestedShapeWithinMaxDepth(t *testing.T) {
	app, tg := testApp(t)
	loginAndInit(t, app, tg)
	ctx := context.Background()
	local := writeLocal(t, "x")
	uploads := []string{
		"/root/z.txt",
		"/root/a/file.txt",
		"/root/deep/inner/file.txt",
		"/rootish/outside.txt",
	}
	for _, remote := range uploads {
		if _, err := app.UploadFile(ctx, local, remote, ConflictFail, false, UploadOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.Mkdir(ctx, "/root/empty"); err != nil {
		t.Fatal(err)
	}

	tree, err := app.Tree(ctx, "/root", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 4 {
		t.Fatalf("tree = %+v", tree)
	}
	wantNames := []string{"a", "deep", "empty", "z.txt"}
	for i, want := range wantNames {
		if tree[i].Name != want {
			t.Fatalf("tree[%d] = %+v, want %s; tree = %+v", i, tree[i], want, tree)
		}
	}
	if len(tree[0].Children) != 1 || tree[0].Children[0].Name != "file.txt" {
		t.Fatalf("a children = %+v", tree[0].Children)
	}
	if len(tree[1].Children) != 1 || tree[1].Children[0].Name != "inner" || len(tree[1].Children[0].Children) != 0 {
		t.Fatalf("deep children = %+v", tree[1].Children)
	}
	for _, node := range tree {
		if node.Path == "/rootish" || node.Name == "outside.txt" {
			t.Fatalf("sibling prefix leaked into tree: %+v", tree)
		}
	}

	shallow, err := app.Tree(ctx, "/root", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range shallow {
		if len(node.Children) != 0 {
			t.Fatalf("maxDepth=1 children = %+v", shallow)
		}
	}
}
