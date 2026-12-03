import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

// Панель собирается в web/dist и отдаётся тем же бинарником (spec §2).
// Алиас @/ — путь shadcn-компонентов к lib/utils.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
  },
  build: { outDir: "dist", target: "es2020", sourcemap: false },
  server: { port: 5173 },
});
