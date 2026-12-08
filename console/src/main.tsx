import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { HashRouter } from "react-router-dom";
import { App } from "./App";
import { BuildGate } from "./build/BuildGate";
import "./design-system/tokens.css";
import "./design-system/styles.css";

createRoot(document.getElementById("root")!).render(
  <StrictMode><BuildGate><HashRouter><App /></HashRouter></BuildGate></StrictMode>,
);
