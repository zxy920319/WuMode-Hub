# Contributing

For Hub web and PWA changes, read and follow the [interaction standard](docs/interaction-standard.zh-CN.md) during design, implementation and review. Report the affected scenarios, results and any verification gaps in the pull request.

Read docs/README.md before selecting work. The current source precedence matters: historical tickets and OpenAPI include superseded assumptions.

Use Go 1.26.8, Node.js 24 or 26 and Python 3. Run `npm ci --ignore-scripts` and `npm run check`. Keep behavior changes focused, include meaningful tests, and record any contract or migration change. For document changes, regenerate with `npm run docs:build` and validate with `npm run docs:check`.

Do not commit `.env`, credentials, private project content, local session logs or browser profiles. Use the current Go contracts and preserve historical fixtures. Do not mark historical acceptance tests passed using prototype interactions as evidence.

Submit changes through a pull request describing behavior, validation and remaining limitations. First-party work uses [MIT + No Capture 1.1](LICENSE). Third-party assets retain their listed licenses.
