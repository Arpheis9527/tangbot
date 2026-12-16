//go:build !windows && !darwin

package main

import (
	"fmt"
	"runtime"
)

// 安卓版走 APK 清单，只能提示下载安装包，不能在应用内替换。
const apkUpdateManifest = "https://raw.githubusercontent.com/Arpheis9527/tangbot/main/update/version.json"

type apkManifest struct {
	VersionCode int    `json:"versionCode"`
	VersionName string `json:"versionName"`
	URL         string `json:"url"`
	Notes       string `json:"notes"`
}

func canSelfUpdate() bool { return false }

func checkPlatformUpdate() (*updateInfo, error) {
	if runtime.GOOS != "android" {
		return nil, fmt.Errorf("当前平台（%s）没有应用内更新，请直接用新程序替换", runtime.GOOS)
	}
	var m apkManifest
	if err := fetchManifest(apkUpdateManifest, &m); err != nil {
		return nil, err
	}
	return &updateInfo{
		Platform:   "android",
		Current:    appVersion,
		Latest:     "v" + m.VersionName,
		LatestCode: m.VersionCode,
		URL:        m.URL,
		Notes:      m.Notes,
		HasUpdate:  m.VersionCode > versionCode,
		CanInstall: false,
	}, nil
}

func applyPlatformUpdate() error {
	return fmt.Errorf("请下载安装包覆盖安装")
}

// maybeCheckPCUpdate 该平台没有启动自动更新。
func maybeCheckPCUpdate() {}
