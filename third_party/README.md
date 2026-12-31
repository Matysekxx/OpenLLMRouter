# Bundled third-party browser dependencies

- Alpine CSP build `@alpinejs/csp@3.17.6` (MIT), retrieved from the official npm registry with `npm pack @alpinejs/csp@3.17.6 --ignore-scripts`. Bundled artifact is `package/dist/cdn.min.js` copied unmodified to `internal/web/assets/alpine-csp.min.js`.
- NPM package integrity: `sha512-QK16UCE0RKyjeq2adGJkXsnDJ86hMensjw93+BybnEgcUz4dMy+e0lhucWjCZpNoKqfiyUBqYHckwVMOCanNuQ==`, source: https://www.npmjs.com/package/@alpinejs/csp/v/3.17.6.
- Alpine license: https://github.com/alpinejs/alpine/blob/v3.17.6/LICENSE.md (copy: Alpine-LICENSE.md).
- The bundle includes Vue `@vue/shared` and `@vue/reactivity` v3.5.41 (MIT); source and license: https://github.com/vuejs/core/blob/v3.5.41/LICENSE (copy: Vue-LICENSE). Bundled license notice is retained in the unmodified minified asset.

Verify the artifact from repository root with `sha256sum -c third_party/alpine.sha256`. No package manager, CDN, or runtime external JavaScript request is needed to serve the dashboard. The CSP package avoids requiring `unsafe-eval` and disables raw `x-html` evaluation.
