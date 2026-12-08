package credential

import (
	"bytes"
	"testing"
)

func TestStoreLoad(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}

	if err := c.Store("1000", []byte("s3cret")); err != nil {
		t.Fatal(err)
	}

	pw, ok := c.Load("1000")
	if !ok || string(pw) != "s3cret" {
		t.Fatalf("读回失败: %q ok=%v", pw, ok)
	}

	// uid 作 AAD：换个 uid 必须解不开。
	if _, ok := c.Load("2000"); ok {
		t.Fatal("不应命中其它 uid")
	}

	c.Delete("1000")
	if _, ok := c.Load("1000"); ok {
		t.Fatal("删除后仍能读到")
	}
}

func TestOverwrite(t *testing.T) {
	c, _ := New()

	_ = c.Store("1", []byte("old"))
	_ = c.Store("1", []byte("new"))

	pw, ok := c.Load("1")
	if !ok || string(pw) != "new" {
		t.Fatalf("覆盖失败: %q ok=%v", pw, ok)
	}
}

func TestCiphertextIsNotPlaintext(t *testing.T) {
	c, _ := New()
	_ = c.Store("1", []byte("password123"))

	c.mu.RLock()
	e := c.items["1"]
	c.mu.RUnlock()

	if bytes.Contains(e.cipher, []byte("password123")) {
		t.Fatal("密文里出现了明文密码")
	}
}
