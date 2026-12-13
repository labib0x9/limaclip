// One button. Click it to sync: green when the sync worked, red when it did
// not. The reason for a failure is written to the log, not shown here.
import { LimaClipService } from "../bindings/limaclip";

const button = document.getElementById("sync");

button.addEventListener("click", async () => {
    if (button.disabled) {
        return;
    }
    button.disabled = true;
    button.className = "sync busy";
    let ok = false;
    try {
        const status = await LimaClipService.SyncNow();
        ok = !status.lastError;
    } catch {
        ok = false;
    }
    button.className = ok ? "sync ok" : "sync fail";
    button.disabled = false;
});
