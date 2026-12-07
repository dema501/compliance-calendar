import { execFileSync } from "node:child_process";
import path from "node:path";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

function readGit(args: string[], fallback: string): string {
  try {
    const out = execFileSync("git", args, {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "ignore"],
    }).trim();
    return out || fallback;
  } catch {
    return fallback;
  }
}

function appVersionPlugin(): Plugin {
  const branch =
    process.env.GIT_BRANCH?.trim() ||
    readGit(["rev-parse", "--abbrev-ref", "HEAD"], "local");
  const sha =
    process.env.GIT_SHA?.trim().slice(0, 7) ||
    readGit(["rev-parse", "--short", "HEAD"], "unknown");
  const version = `${branch}-${sha}`;
  const builtAt = new Date().toISOString();
  const payload =
    JSON.stringify(
      {
        name: "compliance-calendar-frontend",
        version,
        branch,
        sha,
        builtAt,
      },
      null,
      2,
    ) + "\n";

  return {
    name: "app-version",
    transformIndexHtml() {
      return [
        {
          tag: "meta",
          attrs: { name: "app-version", content: version },
          injectTo: "head",
        },
      ];
    },
    configureServer(server) {
      server.middlewares.use("/version.json", (_req, res) => {
        res.setHeader("Content-Type", "application/json; charset=utf-8");
        res.setHeader("Cache-Control", "no-store");
        res.end(payload);
      });
    },
    generateBundle() {
      this.emitFile({
        type: "asset",
        fileName: "version.json",
        source: payload,
      });
    },
  };
}

export default defineConfig({
  plugins: [react(), tailwindcss(), appVersionPlugin()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  server: {
    port: 5173,
    proxy: {
      "/api": {
        target: process.env.API_TARGET || "http://localhost:8080",
        changeOrigin: true,
      },
      "/self-service": {
        target: process.env.KRATOS_TARGET || "http://localhost:4433",
        changeOrigin: true,
      },
      "/sessions": {
        target: process.env.KRATOS_TARGET || "http://localhost:4433",
        changeOrigin: true,
      },
      "/ping": {
        target: process.env.API_TARGET || "http://localhost:8080",
        changeOrigin: true,
      },
    },
  },
});
