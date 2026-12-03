import { defineConfig } from "vite";
import federation from "@originjs/vite-plugin-federation";

export default defineConfig({
  base: "./",
  plugins:[federation({ name:"openice_echo_provider", filename:"remoteEntry.js", exposes:{
    "./Panel":"./src/panel.js", "./Guide":"./src/guide.js"
  } })],
  build:{ target:"esnext", assetsDir:"", assetsInlineLimit:0, modulePreload:false, rollupOptions:{input:"src/container.js"} }
});
