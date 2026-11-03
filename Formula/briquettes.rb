require "download_strategy"

class BriquettesGitDownloadStrategy < GitHubGitDownloadStrategy
  private

  def config_repo
    super
    # Include tags in the same authenticated fetch that updates the source.
    command! "git", args: ["config", "remote.origin.tagOpt", "--tags"], chdir: cached_location
  end

  def env(credential_lookup: false)
    super.tap do |download_env|
      # Homebrew's automatic gh-token handoff only covers its built-in classes.
      # Keep credentials in the download phase and let Homebrew redact them.
      if fetching? && credential_lookup && url.start_with?("https://github.com/") && !download_env.key?("GH_TOKEN")
        token = GitHub::API.credentials
        download_env["GH_TOKEN"] = token if token
      end
    end
  end
end

class Briquettes < Formula
  desc "Start and inspect Briquettes workflow executions"
  homepage "https://github.com/ember-workbench/briquettes"
  head "https://github.com/ember-workbench/briquettes.git", branch: "main",
       using: BriquettesGitDownloadStrategy

  depends_on "go" => :build

  def install
    revision = Utils.safe_popen_read("git", "rev-parse", "HEAD").strip
    tags = Utils.safe_popen_read("git", "tag", "--points-at", revision, "--sort=-version:refname")
    release_version = tags.lines.map(&:strip).find { |tag| tag.match?(/\Av\d+\.\d+\.\d+\z/) }
    odie "Commit #{revision} has no release tag yet. Wait for main CI to tag it, then retry." unless release_version
    ldflags = "-X github.com/ember-workbench/briquettes/internal/buildinfo.Version=#{release_version} " \
              "-X github.com/ember-workbench/briquettes/internal/buildinfo.Revision=#{revision}"
    system "go", "build", "-ldflags", ldflags, "-o", bin/"briquettes", "./cmd/briquettes"
    bin.install_symlink "briquettes" => "mr"
    man1.install "docs/briquettes.1"
    (man1/"mr.1").write ".so man1/briquettes.1\n"
  end

  test do
    assert_match "Usage:", shell_output("#{bin}/mr --help")
    assert_match "workflow get", shell_output("#{bin}/briquettes --help")
    assert_match(/\AClient Version: v\d+\.\d+\.\d+ \(revision [0-9a-f]+,/,
                 shell_output("#{bin}/mr version --url ://invalid 2>/dev/null", 1))
  end
end
