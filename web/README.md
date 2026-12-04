The Docker image builds the Angular app in `frontend/` and copies the
production output here (`/app/web/dist` in the container). You do not need to
build the frontend on the server. A local `index.html` in this folder still
overrides the embedded fallback UI when `WEB_DIR` points at it.
