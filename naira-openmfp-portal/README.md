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

- With `tilt up` running in the repo root, frontend will be available at `http://naira.localhost:3000`.
- Click on the button at the upper right part of the OpenMFP portal and go to `Settings`. There, toggle **Is Development Mode active?** and click on `Save`.

## Session cookies

Session cookies are `HttpOnly`, `SameSite=Strict` and `Secure` by default.
Over plain `http://localhost`, some clients (e.g. Safari) drop `Secure` cookies, so the
session is lost after the Keycloak callback and login redirects in a loop.

Set `ALLOW_INSECURE_LOCALHOST_COOKIES=true` (Helm:
`portal.allowInsecureLocalhostCookies`, enabled in `values-dev.yaml`) to drop
`Secure` for HTTP requests to `localhost` only. Leave it off in production.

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
- `cd backend && npm test` - Compile the backend and run its `node:test` specs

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
