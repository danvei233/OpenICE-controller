import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwind from "@tailwindcss/vite";

export default defineConfig({ resolve: { alias: { "@": new URL("./src", import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"").split("/").map(decodeURIComponent).join("/") } }, plugins: [react(), tailwind()], build: { target: "es2020" } });
