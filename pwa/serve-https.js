// Tiny zero-dependency local HTTPS static server for testing live camera QR scanning
// on a mobile device over LAN (https://192.168.1.207:8443).
const https = require("https");
const fs = require("fs");
const path = require("path");

const PORT = Number(process.env.PORT || 8443);
const PUBLIC_DIR = path.join(__dirname, "public");
const CERT_DIR = path.join(__dirname, ".certs");

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "application/javascript; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".ico": "image/x-icon",
};

const options = {
  key: fs.readFileSync(path.join(CERT_DIR, "key.pem")),
  cert: fs.readFileSync(path.join(CERT_DIR, "cert.pem")),
};

const server = https.createServer(options, (req, res) => {
  const cleanPath = decodeURIComponent((req.url || "/").split("?")[0]);
  const relPath = cleanPath === "/" ? "/index.html" : cleanPath;
  const fullPath = path.join(PUBLIC_DIR, path.normalize(relPath).replace(/^(\.\.[/\\])+/, ""));

  if (!fullPath.startsWith(PUBLIC_DIR)) {
    res.writeHead(403);
    res.end("Forbidden");
    return;
  }

  fs.readFile(fullPath, (err, data) => {
    if (err) {
      res.writeHead(404);
      res.end("Not found");
      return;
    }
    const ext = path.extname(fullPath).toLowerCase();
    res.writeHead(200, {
      "Content-Type": MIME[ext] || "application/octet-stream",
      "Cache-Control": "no-cache",
    });
    res.end(data);
  });
});

server.listen(PORT, "0.0.0.0", () => {
  console.log("");
  console.log("  HTTPS local preview running (live camera enabled):");
  console.log(`  - Local:   https://localhost:${PORT}`);
  console.log(`  - Network: https://192.168.1.207:${PORT}`);
  console.log("");
});
