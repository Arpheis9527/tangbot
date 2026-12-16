//go:build androidlib

package main

/*
#include <jni.h>

static const char* tangbot_jstr(JNIEnv* env, jstring s) {
    return (*env)->GetStringUTFChars(env, s, 0);
}
*/
import "C"

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"
)

func main() {}

var (
	engineMu      sync.Mutex
	engineStarted bool
)

// Java_gg_tangbot_mobile_Native_start 由 Java 在后台线程调用：
// 启动本地 HTTP 服务，把 "端口 token" 写进 filesDir/engine.txt，供 Java 轮询。
// 幂等：Activity 重建时不会起第二个引擎。
//
//export Java_gg_tangbot_mobile_Native_start
func Java_gg_tangbot_mobile_Native_start(env *C.JNIEnv, clazz C.jclass, dir C.jstring) {
	p := C.tangbot_jstr(env, dir)
	if p == nil {
		return
	}
	files := C.GoString(p)
	go func() {
		engineMu.Lock()
		defer engineMu.Unlock()
		if engineStarted {
			return
		}
		if err := runAndroidEngine(files); err != nil {
			_ = os.WriteFile(filepath.Join(files, "engine.err"), []byte(err.Error()), 0600)
			return
		}
		engineStarted = true
	}()
}

func runAndroidEngine(files string) error {
	_ = os.Setenv("TANGBOT_ANDROID", "1")
	setupAndroidResolver()

	groupDir := filepath.Join(files, "data", "default")
	if err := os.MkdirAll(groupDir, 0700); err != nil {
		return fmt.Errorf("建数据目录失败: %w", err)
	}
	ksPath := filepath.Join(groupDir, "keys.json")

	ks := NewKeystore(ksPath, 0)
	if err := ks.Load(); err != nil {
		return fmt.Errorf("读密钥失败: %w", err)
	}
	chain := NewChain(delegationRPCs, mainnetChainID)
	st := NewState()
	run := NewRunner(chain, ks, st)
	batch := NewBatch(run, st)
	srv, err := NewServer(ks, st, run, batch, chain)
	if err != nil {
		return fmt.Errorf("起服务失败: %w", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("监听失败: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	line := fmt.Sprintf("%d %s\n", port, srv.Token())
	if err := os.WriteFile(filepath.Join(files, "engine.txt"), []byte(line), 0600); err != nil {
		return fmt.Errorf("写状态文件失败: %w", err)
	}

	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      6 * time.Minute,
		IdleTimeout:       60 * time.Second,
	}
	go func() { _ = httpSrv.Serve(ln) }()
	go run.pollEvery(context.Background(), 10*time.Second)
	return nil
}

var _ = unsafe.Pointer(nil)
