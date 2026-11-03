class Briquettes < Formula
  desc "Start and inspect Briquettes workflow executions"
  homepage "https://github.com/ember-workbench/briquettes"
  head "https://github.com/ember-workbench/briquettes.git", branch: "main"

  depends_on "go" => :build

  def install
    system "go", "build", "-o", bin/"briquettes", "./cmd/briquettes"
    bin.install_symlink "briquettes" => "mr"
    man1.install "docs/briquettes.1"
    (man1/"mr.1").write ".so man1/briquettes.1\n"
  end

  test do
    assert_match "Usage:", shell_output("#{bin}/mr --help")
    assert_match "workflow get", shell_output("#{bin}/briquettes --help")
  end
end
