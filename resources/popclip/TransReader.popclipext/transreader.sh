#!/bin/bash
# TransReader PopClip 扩展
# 将选中文本发送到 TransReader 本地服务（http://127.0.0.1:<port>/api/translate）。
# 文本通过 stdin 传入；服务未运行时尝试启动应用并重试一次。
# 单词触发查词，多词触发翻译，结果自动显示在 TransReader 窗口。

TEXT="$(cat)"

python3 - "$TEXT" <<'PYEOF'
import json
import os
import subprocess
import sys
import time
import urllib.parse
import urllib.request

text = sys.argv[1].strip()
if not text:
    sys.exit(0)

port = 15487
try:
    with open(os.path.expanduser("~/.transreader/config.json"), encoding="utf-8") as f:
        port = int(json.load(f).get("port", 15487))
except Exception:
    pass

payload = urllib.parse.urlencode({"text": text}).encode("utf-8")
url = "http://127.0.0.1:{}/api/translate".format(port)


def send():
    req = urllib.request.Request(url, data=payload, method="POST")
    with urllib.request.urlopen(req, timeout=5) as resp:
        return resp.status


try:
    send()
except Exception:
    # TransReader 未运行：尝试启动后重试一次
    try:
        subprocess.run(["open", "-a", "TransReader"], timeout=5,
                       capture_output=True)
    except Exception:
        pass
    time.sleep(2.5)
    try:
        send()
    except Exception as exc:
        print("TransReader 未响应: {}".format(exc), file=sys.stderr)
        sys.exit(1)
PYEOF
