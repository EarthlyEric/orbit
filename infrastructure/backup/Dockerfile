FROM alpine:3.22.2

RUN apk add --no-cache age bash coreutils findutils postgresql17-client tzdata

COPY scripts/backup/ /opt/orbit/scripts/backup/
COPY infrastructure/backup/root.crontab /etc/crontabs/root

RUN chmod 0755 /opt/orbit/scripts/backup/*.sh \
    && chmod 0600 /etc/crontabs/root

ENV TZ=UTC \
    ORBIT_BACKUP_EXECUTION_MODE=container \
    ORBIT_BACKUP_DIR=/backups

ENTRYPOINT ["/opt/orbit/scripts/backup/backup-container-entrypoint.sh"]
CMD ["crond", "-f", "-l", "2"]
