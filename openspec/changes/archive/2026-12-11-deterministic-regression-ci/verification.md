# Verification — MIR-022

- Before the change the catalog test passed in an isolated network namespace after its fetch failed. Now the default run skips the live probe explicitly and an opted-in run in that namespace fails with the underlying catalog error.
- The full short/race/coverage test suite, static analysis, and pinned Chromium fixture passed. The browser fixture did not permit non-loopback page requests, and Go dependency lookups were disabled during tests.
- All five independent CI build commands were reproduced using the pinned Go and Node/npm toolchains, with the expected Linux artifacts and native version. The GitHub workflow itself was not dispatched.
