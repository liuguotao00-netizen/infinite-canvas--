// 单 Run 隔离临时目录管理与孤儿回收：对齐影策 yingce-agent/run-directories.mjs。
// 每次 Run 分配独立 run-* 根目录及 home/tmp/agent/work 子目录，写入 .agent-run.json 标记，
// 启动及定时扫描清理已退出进程且超 TTL 的孤儿目录。

import { constants } from "node:fs";
import { lstat, mkdir, mkdtemp, open, readdir, realpath, rename, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { isAbsolute, join } from "node:path";

const markerName = ".agent-run.json";

function processAlive(pid) {
  if (!Number.isSafeInteger(pid) || pid <= 0) return true;
  try {
    process.kill(pid, 0);
    return true;
  } catch (error) {
    return error.code !== "ESRCH";
  }
}

export class RunDirectories {
  constructor({
    root = process.env.AGENT_RUNNER_TEMP_DIR || join(tmpdir(), "mfncanvas-agent-runs"),
    orphanTTL = 24 * 60 * 60 * 1000,
    onError = console.error,
  } = {}) {
    this.root = root;
    this.orphanTTL = orphanTTL;
    this.onError = onError;
    this.active = new Set();
    this.sweeping = null;
  }

  async initialize() {
    if (!isAbsolute(this.root)) throw new Error("AGENT_RUNNER_TEMP_DIR must be absolute");
    await mkdir(this.root, { recursive: true, mode: 0o700 });
    const info = await lstat(this.root);
    if (!info.isDirectory() || info.isSymbolicLink() || (info.mode & 0o077) || (process.getuid && info.uid !== process.getuid())) {
      throw new Error("Agent temporary root must be a private directory owned by the service");
    }
    this.root = await realpath(this.root);
    await this.sweep();
    this.timer = setInterval(() => {
      this.sweep().catch(error => this.onError("Agent orphan cleanup failed", error));
    }, 10 * 60 * 1000);
    this.timer.unref();
    return this;
  }

  async create() {
    const path = await mkdtemp(join(this.root, "run-"));
    const home = join(path, "home");
    const tmp = join(path, "tmp");
    const agent = join(path, "agent");
    const work = join(path, "work");
    this.active.add(path);
    const marker = { version: 1, parentPID: process.pid, childPID: 0, createdAt: Date.now() };
    try {
      await Promise.all([
        mkdir(home, { mode: 0o700 }),
        mkdir(tmp, { mode: 0o700 }),
        mkdir(agent, { mode: 0o700 }),
        mkdir(work, { mode: 0o700 }),
      ]);
      await writeFile(join(path, markerName), JSON.stringify(marker), { mode: 0o600, flag: "wx" });
    } catch (error) {
      this.active.delete(path);
      await rm(path, { recursive: true, force: true });
      throw error;
    }
    return {
      path,
      home,
      tmp,
      agent,
      work,
      childStarted: async pid => {
        marker.childPID = pid;
        await writeFile(join(path, `${markerName}.tmp`), JSON.stringify(marker), { mode: 0o600, flag: "wx" });
        await rename(join(path, `${markerName}.tmp`), join(path, markerName));
      },
      cleanup: async () => {
        this.active.delete(path);
        await rm(path, { recursive: true, force: true });
      },
    };
  }

  sweep(now = Date.now()) {
    if (this.sweeping) return this.sweeping;
    this.sweeping = this.sweepOnce(now).finally(() => {
      this.sweeping = null;
    });
    return this.sweeping;
  }

  async sweepOnce(now) {
    for (const entry of await readdir(this.root, { withFileTypes: true })) {
      if (!/^run-[A-Za-z0-9]+$/.test(entry.name) || !entry.isDirectory() || entry.isSymbolicLink()) continue;
      const path = join(this.root, entry.name);
      if (this.active.has(path)) continue;
      let handle;
      let dirInfo;
      try {
        dirInfo = await lstat(path);
        if (!dirInfo.isDirectory() || dirInfo.isSymbolicLink() || (process.getuid && dirInfo.uid !== process.getuid())) continue;
        handle = await open(join(path, markerName), constants.O_RDONLY | constants.O_NOFOLLOW);
        const markerInfo = await handle.stat();
        if (!markerInfo.isFile() || markerInfo.size > 1024 || (markerInfo.mode & 0o077)) continue;
        const marker = JSON.parse(await handle.readFile("utf8"));
        if (marker.version !== 1 || !Number.isSafeInteger(marker.createdAt)) continue;
        // 父进程与子进程均确认已退出时立即回收，避免崩溃重启后的孤儿目录滞留 24h。
        const parentAlive = marker.parentPID !== process.pid && processAlive(marker.parentPID);
        const childAlive = Boolean(marker.childPID) && processAlive(marker.childPID);
        if (parentAlive || childAlive) continue;
        if (!this.active.has(path)) await rm(path, { recursive: true, force: true });
      } catch (error) {
        if (["ENOENT"].includes(error.code) || error instanceof SyntaxError) {
          // 仅对缺失/损坏标记的残留目录按 orphanTTL 兜底清理，避免误删并发创建中的目录。
          if (dirInfo && now - dirInfo.mtimeMs >= this.orphanTTL && !this.active.has(path)) {
            await rm(path, { recursive: true, force: true }).catch(rmErr => {
              this.onError("Agent orphan directory was retained after cleanup failure", rmErr);
            });
          }
        } else if (error.code !== "ELOOP") {
          this.onError("Agent orphan directory was retained after cleanup failure", error);
        }
      } finally {
        await handle?.close();
      }
    }
  }

  close() {
    clearInterval(this.timer);
  }
}
