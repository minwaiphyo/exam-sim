# ExamSim

ExamSim is a web app for practising university exam papers under configurable exam conditions. The local starter has a React page and a Go health endpoint.

## Run locally

You need Node.js 24 with npm and either Docker Compose or Go 1.26 or newer. Both services are reachable only from your machine.

Start the API from the repository root with Docker running.

```powershell
docker compose up api
```

For a native Go setup, run `go run .` from `api/`. If you keep a portable Windows Go toolchain in `.local/go`, use `..\.local\go\bin\go.exe run .` from `api/`.

Start the web app in a second terminal from the repository root.

```powershell
cd web
npm.cmd ci
npm.cmd run dev
```

Open [ExamSim](http://127.0.0.1:5173). The page shows **API connected** when Vite can reach Go at [the health endpoint](http://127.0.0.1:8080/api/health). On macOS or Linux, use `npm` in place of `npm.cmd`.

## Verify

- From `api/`, run `go test ./...`.
- From `web/`, run `npm.cmd run build` to type-check and build the frontend.

## Project documentation

- [Project description](docs/project-description.md)
- [System design](docs/system-design.md)
- [Release plan](docs/release-plan.md)
