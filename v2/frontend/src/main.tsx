import React from "react";
import { createRoot } from "react-dom/client";
import { App } from "./App";
import { UiErrorBoundary } from "./components/UiErrorBoundary";
import "./themes/styles/styles.css";

createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <UiErrorBoundary>
      <App />
    </UiErrorBoundary>
  </React.StrictMode>
);
