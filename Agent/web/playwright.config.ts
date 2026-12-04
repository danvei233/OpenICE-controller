import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir:"tests", timeout:30000, workers:1, reporter:"list",
  use:{
    baseURL:"http://127.0.0.1:4187", viewport:{width:1440,height:900},
    launchOptions:{executablePath:process.env.OPENICE_TEST_BROWSER || undefined}
  },
  webServer:{command:"npm run dev -- --host 127.0.0.1 --port 4187 --strictPort",url:"http://127.0.0.1:4187",reuseExistingServer:false}
});
