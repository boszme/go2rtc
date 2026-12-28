FROM ghcr.io/alexxit/go2rtc:dev
# go2rtc binary for linux/arm64, see CHANGELOG.md for the source commit
ADD go2rtc_linux_arm64.tar.gz /usr/local/bin/
ENTRYPOINT ["/sbin/tini", "--", "go2rtc", "-config", "{\"api\":{\"static_dir\":\"/var/www/go2rtc\"}}", "-config", "/config/go2rtc_tapo_test.yaml"]
