import { writeFileSync } from "node:fs";
// Trigger one kernel build after Vite has finished replacing all embedded files.
writeFileSync(new URL("../../webassets.air", import.meta.url), String(Date.now()));
