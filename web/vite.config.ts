import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// Панель собирается в web/dist и отдаётся тем же бинарником (spec §2).
export default defineConfig({
  plugins: [react()],
  build: { outDir: "dist", target: "es2020", sourcemap: false },
  server: { port: 5173 },
});
