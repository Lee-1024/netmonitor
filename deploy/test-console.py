"""Run from repository root after building web/dist and the server."""
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile
from playwright.sync_api import sync_playwright, expect


def check(base, password, token):
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(headless=True)
        api = playwright.request.new_context(base_url=base)
        assert api.post("/api/v1/login", data={"username": "admin", "password": password}).ok
        for role in ("analyst", "viewer"):
            assert api.post("/api/v1/users", data={"username": role, "password": password, "role": role}).ok
        assert api.post("/api/v1/agent/events", headers={"Authorization": "Bearer " + token},
                        data={"events": [{"id": "test", "kind": "exec", "payload": {"comm": "testcmd", "process_key": "a"*64, "pid": 45, "parent_key": "b"*64, "parent_pid": 44}}]}).ok
        assert api.post("/api/v1/agent/events", headers={"Authorization": "Bearer " + token},
                        data={"events": [{"id": "child", "kind": "exec", "payload": {"comm": "child", "pid": 46,
                        "parent_key": "a"*64, "parent_pid": 45, "process_key": "c"*64}}]}).ok
        rows = [{"id": str(i), "kind": "connection_summary", "payload": {
            "local": "127.0.0.1:" + str(40000+i), "remote": "127.0.0.1:80",
            "dns_candidates": [{"domain": "link.test", "resolver": "127.0.0.53:53",
                                "transport": "tcp", "source": "matched_dns", "confidence": "client_address"}]
        }} for i in range(101)]
        rows.append({"id": "dns", "kind": "dns_packet", "payload": {
            "questions": [{"name": "link.test."}], "response": True, "rcode": 0}})
        for batch in (rows[:100], rows[100:]):
            assert api.post("/api/v1/agent/events", headers={"Authorization": "Bearer " + token},
                            data={"events": batch}).ok
        for role in ("admin", "analyst", "viewer"):
            page = browser.new_page(timezone_id="Asia/Shanghai")
            page.set_default_timeout(8000)
            page.goto(base + "/#page=2&q=testcmd")
            page.locator('input[autocomplete=username]').fill(role)
            page.locator('input[type=password]').fill(password)
            page.get_by_role("button", name="登 录").click()
            expect(page.get_by_text("testcmd (PID 45)", exact=True)).to_be_visible()
            page.reload()
            expect(page.locator("input[value=testcmd]")).to_be_visible()
            expect(page.get_by_text("Asia/Shanghai", exact=False)).to_be_visible()
            expect(page.get_by_role("button", name="用户管理")).to_have_count(int(role == "admin"))
            export = page.get_by_role("button", name="按当前条件导出本页 JSON")
            if role == "viewer":
                expect(export).to_have_count(0)
                page.goto(base + "/#page=11")
                expect(page.get_by_text("页面不存在或当前账号无权访问")).to_be_visible()
                page.go_back()
            else:
                with page.expect_download() as download:
                    export.click()
                assert json.loads(download.value.path().read_text(encoding="utf8"))["items"][0]["id"] == "test"
            page.get_by_role("button", name="JSON", exact=True).first.click()
            page.get_by_role("button", name="进程详情").click()
            expect(page.get_by_text("PID 44", exact=True)).to_be_visible()
            page.get_by_text("child · PID 46", exact=True).click()
            expect(page.get_by_text("PID 45", exact=True)).to_be_visible()
            page.get_by_text("查看同一时间窗的连接").click()
            page.wait_for_url("**/*#page=4*")
            assert "process=" + "c"*64 in page.url and "from=" in page.url and "to=" in page.url
            if role == "admin":
                assert api.post("/api/v1/agent/heartbeat", headers={"Authorization": "Bearer " + token},
                                data={"os":"linux","arch":"amd64","status":"stopped"}).ok
                assert api.post("/api/v1/releases", data={"version":"test-only","os":"linux","arch":"amd64",
                                "url":"https://example.test/agent","sha256":"0"*64,"signature":"A"*86+"=="}).ok
                assert api.post("/api/v1/upgrades", data={"host_id":"local","version":"test-only",
                                "not_before":"2099-01-01T00:00:00Z","expires_at":"2099-01-02T00:00:00Z"}).ok
                page.goto(base + "/#page=3")
                expect(page.get_by_text("pending", exact=True)).to_be_visible()
                expect(page.get_by_text("离线", exact=True)).to_be_visible()
                expect(page.get_by_text("2099/1/1 08:00:00", exact=True)).to_be_visible()
                page.goto(base + "/#page=4")
                expect(page.get_by_text("127.0.0.1:40100", exact=True)).to_be_visible()
                page.get_by_role("button", name="下一页").click()
                expect(page.get_by_text("127.0.0.1:40000", exact=True)).to_be_visible()
                expect(page.get_by_text("127.0.0.1:40100", exact=True)).to_have_count(0)
                page.get_by_role("button", name="上一页").click()
                expect(page.get_by_text("127.0.0.1:40100", exact=True)).to_be_visible()
                page.get_by_role("button", name="link.test").first.click()
                page.get_by_text("检索同主机 DNS 报文").click()
                expect(page.get_by_text("应答 · link.test. · RCODE 0")).to_be_visible()
                assert "host_id=local" in page.url and "dns_domain=link.test" in page.url
            if role == "viewer":
                page.goto(base + "/#page=1")
                expect(page.get_by_text("主机实时状态已连接")).to_be_visible()
                assert api.post("/api/v1/agent/heartbeat", headers={"Authorization": "Bearer " + token},
                                data={"status":"online","version":"live-check"}).ok
                expect(page.get_by_text("live-check", exact=True)).to_be_visible(timeout=12000)
            page.close()
            print(role, "passed")
        browser.close()


with tempfile.TemporaryDirectory() as directory:
    root = Path(directory)
    password, token = secrets.token_hex(16), secrets.token_hex(16)
    cfg = root / "config.json"
    cfg.write_text(json.dumps({"Accounts": True, "BootstrapPassword": password, "AgentTokens": {"local": token}}))
    env = {k: v for k, v in os.environ.items() if not k.startswith("NETMONITOR_")}
    proc = subprocess.Popen([sys.argv[1], "--config", str(cfg), "--db", str(root / "test.db"),
                             "--listen", "127.0.0.1:0", "--artifact-dir", str(root / "empty")],
                            stderr=subprocess.PIPE, env=env)
    try:
        for line in proc.stderr:
            log = json.loads(line)
            if "listen" in log:
                check("http://" + log["listen"], password, token)
                break
        else:
            raise RuntimeError("server startup failed")
    finally:
        proc.terminate()
        proc.wait(timeout=10)
