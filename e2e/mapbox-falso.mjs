// Stands in for Mapbox in development and in the browser tests: every tile is a plain gray square.
import { createServer } from "node:http";

const tile = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGN48eQ+AAVjAqygG1QvAAAAAElFTkSuQmCC",
  "base64",
);

createServer((req, res) => {
  const url = new URL(req.url ?? "/", "http://localhost");
  if (url.pathname === "/health") return res.end("ok");
  if (!url.pathname.startsWith("/styles/v1/") || !url.searchParams.get("access_token")) {
    res.statusCode = 401;
    return res.end();
  }
  res.setHeader("Content-Type", "image/png");
  res.end(tile);
}).listen(8783, "127.0.0.1");
