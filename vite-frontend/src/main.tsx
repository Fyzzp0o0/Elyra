import ReactDOM from "react-dom/client";
import { BrowserRouter } from "react-router-dom";

import App from "./App.tsx";
import { ErrorBoundary, reloadOnce } from "./components/error-boundary";
import { Provider } from "./provider.tsx";

import "@/styles/globals.css";
import { loadFlagFont } from "@/utils/flags";

// A page chunk from the previous build is gone after an upgrade: reload
// to pick up the new build. When that already happened in the last
// minute, the error reaches the page's ErrorBoundary, which offers a reload.
window.addEventListener("vite:preloadError", (event) => {
  if (reloadOnce()) event.preventDefault();
});



loadFlagFont();

const Router = BrowserRouter;

ReactDOM.createRoot(document.getElementById("root")!).render(
  <Router>
    <Provider>
      <ErrorBoundary fullScreen>
        <App />
      </ErrorBoundary>
    </Provider>
  </Router>,
);
