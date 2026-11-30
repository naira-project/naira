# naira-openmfp-portal

OpenMFP Portal

## Prerequisites

- Node.js >= 24.0.0
- npm >= 11.0.0

## Installation

```bash
npm install
```

This will install dependencies for both frontend and backend.

## Development

Start both frontend and backend in development mode:

```bash
npm start
```

- With `tilt up` running in the repo root, frontend will be available at `http://localhost:3000`.
- Click on the button at the upper right part of the OpenMFP portal and go to `Settings`. There, toggle **Is Development Mode active?** and click on `Save`.

## Session cookies

Session cookies are `HttpOnly`, `SameSite=Strict`, and `Secure` by default.
For local HTTP development, set `ALLOW_INSECURE_LOCALHOST_COOKIES=true`
(`portal.allowInsecureLocalhostCookies` in Helm). This disables `Secure` only
for HTTP requests to `localhost`; HTTPS and other hostnames remain secure.
The local Kubernetes manifest and Helm `values-dev.yaml` enable this option.
Without it, clients that reject secure cookies on HTTP cannot retain the
session after the Keycloak callback and repeatedly redirect to login.

After changing this setting, clear existing portal cookies once if the browser
refuses to replace an older secure cookie. Keep the default for production.

Run the backend session regression tests with `npm test` from `backend/`.

## Build

Build both frontend and backend:

```bash
npm run build
```

## Project Structure

- `backend/` - NestJS backend application
- `frontend/` - Angular frontend application
- `Dockerfile` - Multi-stage build for the production container image

## Available Scripts

- `npm start` - Start both frontend and backend in development mode
- `npm run build` - Build both applications
- `npm run start:ui` - Start only frontend
- `npm run start:server` - Start only backend
- `npm run build:ui` - Build only frontend
- `npm run build:server` - Build only backend

## kind Cluster Deployment

The portal is deployed as a container in the local kind cluster as part of the platform.
Use the Tiltfile in the repo root:

```bash
# Deploy the full platform, port-forwarding the portal to localhost:3000
tilt up

# Deploy only the portal and what it depends on
tilt up portal

# Remove the platform from the cluster
tilt down
```
