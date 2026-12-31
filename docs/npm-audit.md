# npm audit · 2026-12-31

Ran `npm audit --json` against both lockfiles, including development dependencies.
Each row counts affected packages in one dependency tree. Packages can occur in both.

| Directory | Low | Moderate | High | Critical | Total |
| --- | ---: | ---: | ---: | ---: | ---: |
| Repository root | 0 | 16 | 12 | 3 | 31 |
| desktop | 0 | 7 | 22 | 5 | 34 |

The root report marked `concurrently`, `shell-quote` and `vite` as critical.
The desktop report marked `cross-spawn`, `tar`, `tinypool`, `vite` and
`vitest` as critical. These include transitive findings. The counts alone
do not establish exposure in the deployed router.

## Remediation

Updated the workspace lockfile and the desktop Electron, builder, test and
bundling dependencies. Desktop overrides keep tar, minimatch and semver on
patched versions. Both follow-up npm audits reported zero findings on
2026-12-31. The desktop bundle and local tests cover the build scripts.
Release signing and native installer packaging still require separate testing.
