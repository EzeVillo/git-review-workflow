#!/bin/sh
# Run in the .NET SDK image with the fixture at /fixture (read-only) and /output
# writable. The pull request must start with two failing tests, and the
# correction of the film must make the five of them pass.
set -eu
git config --global --add safe.directory '*'
git clone -q --no-local --branch rate-limit /fixture/origin.git /tmp/pr
cd /tmp/pr
if dotnet test --logger 'console;verbosity=normal' > /output/before-tests.txt 2>&1; then
    echo 'The original boundary bug unexpectedly passed.' >&2
    exit 1
fi
grep -F 'Failed RateLimiterTests.BlocksOnceFiveAreUsed' /output/before-tests.txt
grep -F 'Failed LoginTests.BlocksTheSixthAttempt' /output/before-tests.txt
grep -E '(Total tests|Passed|Failed): ' /output/before-tests.txt
sed -i 's/attempts > Policy.MaxAttempts/attempts >= Policy.MaxAttempts/' src/RateLimiter.cs
dotnet test --logger 'console;verbosity=normal' > /output/after-tests.txt 2>&1 || { cat /output/after-tests.txt; exit 1; }
grep -E '^ *Passed |(Total tests|Passed): ' /output/after-tests.txt
