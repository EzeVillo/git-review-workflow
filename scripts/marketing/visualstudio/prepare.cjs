// The same pull request as ../fixture.cjs, in C#, for the Visual Studio capture.
// Usage: node prepare.cjs <new directory>
const fs = require('node:fs');
const path = require('node:path');
const cp = require('node:child_process');
const root = process.argv[2];
if (!root || (fs.existsSync(root) && fs.readdirSync(root).length)) throw new Error('Pass a new directory');
const author = path.join(root, 'author'), origin = path.join(root, 'origin.git'), repo = path.join(root, 'login-service');

const project = version => `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <TargetFramework>net8.0</TargetFramework>
    <Version>${version}</Version>
    <ImplicitUsings>enable</ImplicitUsings>
    <Nullable>enable</Nullable>
    <IsTestProject>true</IsTestProject>
  </PropertyGroup>
  <ItemGroup>
    <PackageReference Include="Microsoft.NET.Test.Sdk" Version="17.11.1" />
    <PackageReference Include="xunit" Version="2.9.2" />
    <PackageReference Include="xunit.runner.visualstudio" Version="2.8.2" />
  </ItemGroup>
</Project>
`;
const base = {
    '.gitignore': 'bin/\nobj/\n.vs/\n',
    // Exactly what Visual Studio writes: anything missing, it adds on the first
    // build, and git review refuses to start over local changes.
    'LoginService.sln': `
Microsoft Visual Studio Solution File, Format Version 12.00
# Visual Studio Version 18
VisualStudioVersion = 18.0.0.0
MinimumVisualStudioVersion = 10.0.40219.1
Project("{9A19103F-16F7-4668-BE54-9A1E7A4F7556}") = "LoginService", "LoginService.csproj", "{2E0DE0EA-ABCD-4BE0-8600-234BABBD2404}"
EndProject
Global
\tGlobalSection(SolutionConfigurationPlatforms) = preSolution
\t\tDebug|Any CPU = Debug|Any CPU
\t\tRelease|Any CPU = Release|Any CPU
\tEndGlobalSection
\tGlobalSection(ProjectConfigurationPlatforms) = postSolution
\t\t{2E0DE0EA-ABCD-4BE0-8600-234BABBD2404}.Debug|Any CPU.ActiveCfg = Debug|Any CPU
\t\t{2E0DE0EA-ABCD-4BE0-8600-234BABBD2404}.Debug|Any CPU.Build.0 = Debug|Any CPU
\t\t{2E0DE0EA-ABCD-4BE0-8600-234BABBD2404}.Release|Any CPU.ActiveCfg = Release|Any CPU
\t\t{2E0DE0EA-ABCD-4BE0-8600-234BABBD2404}.Release|Any CPU.Build.0 = Release|Any CPU
\tEndGlobalSection
\tGlobalSection(SolutionProperties) = preSolution
\t\tHideSolutionNode = FALSE
\tEndGlobalSection
\tGlobalSection(ExtensibilityGlobals) = postSolution
\t\tSolutionGuid = {6B0C3A52-5C0E-4E0B-9C55-0E1B7C1D2F31}
\tEndGlobalSection
EndGlobal
`.replace(/\n/g, '\r\n'),
    'LoginService.csproj': project('1.4.0'),
    'docs/api.md': '# Login API\n\n## POST /login\n\n| Status | When                   |\n| ------ | ---------------------- |\n| 200    | The password is right  |\n| 401    | The password is wrong  |\n',
    'src/Errors.cs': `namespace Login;

public class InvalidCredentials : Exception;
`,
    'src/LoginOptions.cs': `namespace Login;

public static class LoginOptions
{
    public const int Port = 3000;
}
`,
    'src/LoginEndpoint.cs': `namespace Login;

public class LoginEndpoint(Func<string, string, bool> verify)
{
    public string SignIn(string email, string password)
    {
        if (!verify(email, password)) throw new InvalidCredentials();

        return email;
    }
}
`,
    'tests/LoginTests.cs': `using Login;
using Xunit;

public class LoginTests
{
    [Fact]
    public void SignsInWithTheRightPassword()
    {
        var login = new LoginEndpoint((_, password) => password == "right");
        Assert.Equal("a@example.com", login.SignIn("a@example.com", "right"));
    }
}
`,
};
const pullRequest = {
    'LoginService.csproj': project('1.5.0'),
    'appsettings.example.json': '{\n  "LoginWindowSeconds": 60\n}\n',
    'docs/api.md': base['docs/api.md'] + '| 429    | Too many attempts      |\n',
    'docs/runbook.md': '# Login runbook\n\nA spike in `login_blocked` means that somebody is guessing passwords.\n',
    'src/Errors.cs': base['src/Errors.cs'] + `
public class TooManyAttempts(int retryAfter) : Exception
{
    public int RetryAfter => retryAfter;
}
`,
    'src/LoginOptions.cs': base['src/LoginOptions.cs'].replace('3000;\n', '3000;\n    public const int WindowSeconds = 60;\n'),
    'src/Metrics.cs': `namespace Login;

public static class Metrics
{
    private static readonly Dictionary<string, int> Counters = [];

    public static void Count(string name) =>
        Counters[name] = Counters.GetValueOrDefault(name) + 1;
}
`,
    'src/Policy.cs': `namespace Login;

// Five attempts per window. The sixth has to wait.
public static class Policy
{
    public const int MaxAttempts = 5;
    public const int WindowSeconds = LoginOptions.WindowSeconds;
}
`,
    'src/RateLimiter.cs': `namespace Login;

public static class RateLimiter
{
    // \`attempts\` are the ones already used in this window.
    public static bool IsAllowed(int attempts)
    {
        if (attempts > Policy.MaxAttempts)
        {
            return false;
        }

        return true;
    }
}
`,
    'src/AttemptStore.cs': `namespace Login;

public class AttemptStore
{
    private readonly List<(string Email, DateTime At)> seen = [];

    public int Used(string email) => seen.Count(attempt =>
        attempt.Email == email &&
        attempt.At > DateTime.UtcNow.AddSeconds(-Policy.WindowSeconds));

    public void Add(string email) => seen.Add((email, DateTime.UtcNow));
}
`,
    'src/LoginEndpoint.cs': `namespace Login;

public class LoginEndpoint(Func<string, string, bool> verify, AttemptStore attempts)
{
    public string SignIn(string email, string password)
    {
        if (!RateLimiter.IsAllowed(attempts.Used(email)))
        {
            Metrics.Count("login_blocked");
            throw new TooManyAttempts(Policy.WindowSeconds);
        }

        attempts.Add(email);
        if (!verify(email, password)) throw new InvalidCredentials();

        return email;
    }
}
`,
    'tests/LoginTests.cs': `using Login;
using Xunit;

public class LoginTests
{
    private readonly LoginEndpoint login = new((_, password) => password == "right", new());

    [Fact]
    public void SignsInWithTheRightPassword() =>
        Assert.Equal("a@example.com", login.SignIn("a@example.com", "right"));

    [Fact]
    public void BlocksTheSixthAttempt()
    {
        for (var i = 0; i < 5; i++)
            Assert.Throws<InvalidCredentials>(() => login.SignIn("a@example.com", "wrong"));
        var blocked = Assert.Throws<TooManyAttempts>(() => login.SignIn("a@example.com", "right"));
        Assert.Equal(60, blocked.RetryAfter);
    }
}
`,
    'tests/RateLimiterTests.cs': `using Login;
using Xunit;

public class RateLimiterTests
{
    [Fact]
    public void AllowsTheFifthAttempt() => Assert.True(RateLimiter.IsAllowed(4));

    [Fact]
    public void BlocksOnceFiveAreUsed() => Assert.False(RateLimiter.IsAllowed(5));

    [Fact]
    public void KeepsBlockingAfterThat() => Assert.False(RateLimiter.IsAllowed(6));
}
`,
};
const order = [
    ['src/Policy.cs', false, 'Start here: five attempts per minute. Everything else has to match this rule.'],
    ['src/RateLimiter.cs', true, 'Check the boundary. With five attempts already used, the next one must be blocked.'],
    ['src/LoginEndpoint.cs', true, 'The limit runs before the password check, so a blocked login never reaches the user store.'],
    ['src/AttemptStore.cs', false, 'Counts the attempts of each email and forgets the ones outside the window.'],
    ['src/Errors.cs', false, 'The error behind the 429, with the seconds left to retry.'],
    ['src/LoginOptions.cs', false, 'The length of the window.'],
    ['src/Metrics.cs', false, 'One counter, to notice an attack.'],
    ['tests/RateLimiterTests.cs', false, 'Both sides of the boundary. Run these before you finish.'],
    ['tests/LoginTests.cs', false, 'The same rule through the endpoint: the sixth attempt is blocked.'],
    ['docs/api.md', false, 'Documents the new status.'],
    ['docs/runbook.md', false, 'What to look at when logins get blocked.'],
    ['appsettings.example.json', false, 'The new setting, with its default.'],
    ['LoginService.csproj', false, 'Version only.'],
];
const git = (cwd, ...args) => cp.execFileSync('git', ['-c', 'core.autocrlf=false', ...args], {cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe']});
const write = files => {
    for (const [name, content] of Object.entries(files)) {
        fs.mkdirSync(path.dirname(path.join(author, name)), {recursive: true});
        fs.writeFileSync(path.join(author, name), content);
    }
};
const commit = message => {git(author, 'add', '.'); git(author, 'commit', '-m', message);};
fs.mkdirSync(author, {recursive: true});
git(author, 'init', '-b', 'main');
git(author, 'config', 'user.name', 'Demo Author'); git(author, 'config', 'user.email', 'author@example.com');
write(base); commit('Sign people in');
git(author, 'switch', '-c', 'rate-limit');
write(pullRequest); commit('Limit login attempts');
write({'.review/walkthrough.md': '# Walkthrough\n\n## Heads-up\nFive attempts, then a one-minute wait. The limiter and the login endpoint carry the risk.\n\n'
    + order.map(([file, key, why], i) => `## ${i + 1}. ${file}\n${key ? '> key\n' : ''}${why}\n`).join('\n')});
commit('Explain the reading order');
git(root, 'clone', '--bare', author, origin);
git(root, '--git-dir', origin, 'symbolic-ref', 'HEAD', 'refs/heads/main');
git(root, 'clone', origin, repo);
for (const [key, value] of [['user.name', 'Demo Reviewer'], ['user.email', 'reviewer@example.com'], ['reviewworkflow.base', 'main'], ['core.autocrlf', 'false'], ['core.filemode', 'false']]) git(repo, 'config', key, value);
console.log(repo);
