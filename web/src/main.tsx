import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { App } from "@/App";
import { ToastProvider } from "@/components/ui/toast";
import { TooltipProvider } from "@/components/ui/tooltip";
import { applyPreferencesToDOM, loadPreferences } from "@/lib/preferences";
import "@/index.css";

applyPreferencesToDOM(loadPreferences());

const rootEl = document.getElementById("root");
if (!rootEl) {
  throw new Error("Root element #root not found");
}

createRoot(rootEl).render(
  <StrictMode>
    <TooltipProvider delay={300}>
      <ToastProvider position="bottom-right">
        <App />
      </ToastProvider>
    </TooltipProvider>
  </StrictMode>,
);
