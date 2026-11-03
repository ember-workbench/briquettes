class Briquettes < Formula
  desc "Start and inspect Briquettes workflow executions"
  homepage "https://github.com/ember-workbench/briquettes"
  head "https://github.com/ember-workbench/briquettes.git", branch: "main"

  depends_on "go" => :build

  def install
    # Homebrew's HEAD checkout excludes tags. Fetch them before resolving the
    # release on this exact commit; an older ancestor's tag is not our version.
    system "git", "fetch", "--tags", "origin"
    revision = Utils.safe_popen_read("git", "rev-parse", "HEAD").strip
    tags = Utils.safe_popen_read("git", "tag", "--points-at", revision, "--sort=-version:refname")
    release_version = tags.lines.map(&:strip).find { |tag| tag.match?(/\Av\d+\.\d+\.\d+\z/) } || "devel"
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
    assert_match(/\AClient Version: (?:v\d+\.\d+\.\d+|devel) \(revision [0-9a-f]+,/,
                 shell_output("#{bin}/mr version --url ://invalid 2>/dev/null", 1))
  end
end
