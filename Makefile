.PHONY: bootstrap dev test lint build contract-check tokens security-test observability-test backup-run backup-install backup-scheduler-stop backup-script-test backup-test backup-restore
bootstrap:
	npm ci
	cd backend && go mod download
dev:
	docker compose --env-file .env -f infrastructure/compose.yaml up --build
test:
	cd backend && go test ./...
	npm test
lint:
	cd backend && go vet ./...
	npm run lint
build:
	cd backend && go build ./cmd/...
	npm run build
contract-check:
	npm run contract-check
tokens:
	node scripts/generate-tokens.mjs
security-test:
	cd backend && go test ./internal/transport/http -run '^TestRouterDoesNotGrantCrossOriginCORS$$' -count=1
	bash scripts/test-caddy-security.sh
	bash scripts/test-tunnel-compose.sh
observability-test:
	cd backend && go test ./internal/observability ./cmd/server -count=1
	cd backend && go test ./internal/transport/http -run 'TestMetricsAndStructuredHTTPLogsExcludeRequestData|TestLocationRoutesRequireBearerAndBindIngestToSessionDevice|TestRouterDoesNotGrantCrossOriginCORS' -count=1
	bash scripts/test-prometheus-config.sh
	bash scripts/test-prometheus-runtime.sh
backup-run:
	bash scripts/backup/compose-backup.sh run
backup-install:
	bash scripts/backup/install-ops.sh
backup-scheduler-stop:
	bash scripts/backup/compose-backup.sh down
backup-script-test:
	bash scripts/backup/test-backup-postgres.sh
	bash scripts/backup/test-backup-schedule.sh
backup-test:
	bash scripts/backup/test-restore-drill.sh
backup-restore:
	@test -n "$(BACKUP_ARCHIVE)" || { echo "Set BACKUP_ARCHIVE to an encrypted archive path"; exit 2; }
	bash scripts/backup/restore-drill.sh "$(BACKUP_ARCHIVE)"
