# M0 手動驗收

此文件不是 PASS 證據；執行後應將命令、exit code、環境和報告寫入 goal-progress。

1. 按 README 安裝依賴與執行三端 build/test/lint。確認 APK 顯示 Orbit，無定位權限。
2. `adb install -r android/app/build/outputs/apk/debug/app-debug.apk`；開啟 App，前往關於再返回。執行 connectedDebugAndroidTest。不得使用合成結果代替裝置測試。
3. 使用可丟棄資料庫執行 migration integration，確認 up/up、reconnect、singleton constraint、down/down/up 全部通過。測試會刪除身份，不得指向正式 DB。
4. Compose up 後執行 smoke，重啟 api 再執行 smoke；同一 DB volume 的 instance_id 不變。移除容器但保留 volume 後重建，再比較 ID。
5. 分別以空 prefix、`/orbit` 測試 discovery/Console，後者不可從無 prefix 路徑取得 discovery。公開 ready 必須 404，內部 ready 在 DB/Redis 健康時 200，任一依賴故障時 503 且無內部錯誤。
6. Console 鍵盤 Tab 順序／skip link／焦點可見；hash login 頁無密碼輸入；切斷網路／拒絕 health 時顯示錯誤並可重試。不可顯示假裝置數或座標。
7. M0 的 register/login/admin/location/place/ws 全部未實作，不能因為 UI 隱藏就認定後續授權已通過。
8. 檢查 log 不含 request query、credentials、IP、位置。檢查 DB/Redis 無 host port；只有 Caddy 公開。

M1 的三角色、Instance 憑證隔離、MFA、分享撤銷與 M5 Place scope 不在 M0 驗收範圍，保持待辦。
