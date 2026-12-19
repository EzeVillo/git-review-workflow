// Serves a directory as a stand-in for the GitHub API and release downloads.
// web-install uses GIT_REVIEW_MIRROR=http://127.0.0.1:port and requests
//   /api/repos/<repo>/releases/latest
//   /github/<repo>/releases/download/<tag>/<file>
// Prints the base URL on stdout and stays up until stdin closes or the process
// is killed. CI smoke owns the process; this file does not publish anything.
import fs from "node:fs";
import http from "node:http";
import path from "node:path";

const root = path.resolve(process.argv[2] || "");
if (!root || !fs.existsSync(root)) {
  console.error("usage: node scripts/local-release-server.mjs <dir> [port]");
  process.exit(1);
}
const port = Number(process.argv[3] || 0);
const server = http.createServer((req, res) => {
  let rel = "/";
  try {
    rel = decodeURIComponent(new URL(req.url || "/", "http://127.0.0.1").pathname);
  } catch {
    res.writeHead(400);
    res.end("bad path");
    return;
  }
  if (rel.split("/").includes("..")) {
    res.writeHead(400);
    res.end("bad path");
    return;
  }
  const file = path.resolve(root, "." + rel);
  if (file !== root && !file.startsWith(root + path.sep)) {
    res.writeHead(400);
    res.end("bad path");
    return;
  }
  fs.readFile(file, (err, data) => {
    if (err) {
      res.writeHead(404);
      res.end("not found");
      return;
    }
    res.writeHead(200);
    res.end(data);
  });
});
server.listen(port, "127.0.0.1", () => {
  const addr = server.address();
  // writeSync: piped stdout is block-buffered, and the smoke script waits on this line.
  fs.writeSync(1, `http://127.0.0.1:${addr.port}\n`);
});
