import { defineConfig } from "mygo-cli";

export default defineConfig({
  name: "Buoy",
  identifier: "com.buoy.app",
  version: "0.3.0",
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
});
