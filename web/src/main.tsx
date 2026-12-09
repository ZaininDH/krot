import { createRoot } from "react-dom/client";
import { App } from "./app";
// шрифты локально: latin + cyrillic, версия пинится lock-файлом (CDN @latest
// давал только latin — кириллица рисовалась системным фолбэком)
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "./index.css";

createRoot(document.getElementById("root")!).render(<App />);
