# Placeholder formula: version 0.1.0 and every sha256 below are TODO until a release exists.
# After a release, fill the hashes from checksums.txt and copy this file to a tap repo.
class Certferry < Formula
  desc "Finds TLS certificates that break at the 2027 and 2029 changes"
  homepage "https://github.com/natikchhabra/certferry"
  version "0.1.0"
  license "AGPL-3.0-only"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/natikchhabra/certferry/releases/download/v0.1.0/certferry_0.1.0_darwin_arm64.tar.gz"
      sha256 "TODO_SHA256_DARWIN_ARM64"
    else
      url "https://github.com/natikchhabra/certferry/releases/download/v0.1.0/certferry_0.1.0_darwin_amd64.tar.gz"
      sha256 "TODO_SHA256_DARWIN_AMD64"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/natikchhabra/certferry/releases/download/v0.1.0/certferry_0.1.0_linux_arm64.tar.gz"
      sha256 "TODO_SHA256_LINUX_ARM64"
    else
      url "https://github.com/natikchhabra/certferry/releases/download/v0.1.0/certferry_0.1.0_linux_amd64.tar.gz"
      sha256 "TODO_SHA256_LINUX_AMD64"
    end
  end

  def install
    bin.install "certferry"
  end

  test do
    # -h prints usage and exits with a non-zero code, so only check the output.
    assert_match "certferry check", shell_output("#{bin}/certferry check -h 2>&1", 2)
  end
end
