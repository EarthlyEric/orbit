# ADR-0001：Monorepo + Kotlin / Go / TypeScript

- **狀態**：Accepted
- **決策**：使用 `android/` Kotlin Compose MD3、`backend/` Go Chi、`console/` React TypeScript Vite；PostgreSQL/PostGIS + Redis；Docker Compose + Caddy。
- **脈絡**：須滿足 Android 原生定位、Self-Hosted、管理 Console 與兩端統一 UI。
- **結果**：三種語言需分別 CI 與 lockfile；透過 OpenAPI、Design Tokens、WebSocket schema 保持一致。
- **不採用**：Android WebView 作主要 App；Kotlin/JS Console；一開始微服務/Kubernetes。
