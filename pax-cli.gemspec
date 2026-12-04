require "rubygems"

Gem::Specification.new do |spec|
  spec.name = "pax-cli"
  spec.version = ENV.fetch("PAX_VERSION", "1.0.0")
  spec.platform = Gem::Platform.new(ENV.fetch("PAX_GEM_PLATFORM", Gem::Platform.local.to_s))
  spec.summary = "Build and convert software packages with Pax"
  spec.description = "Pax is a Go command-line tool for building and converting software packages."
  spec.authors = ["Kuzey Bilgin"]
  spec.license = "MIT"
  spec.homepage = "https://github.com/meenbeese/pax"
  spec.metadata = {
    "source_code_uri" => "https://github.com/meenbeese/pax",
    "bug_tracker_uri" => "https://github.com/meenbeese/pax/issues"
  }
  spec.files = %w[LICENSE.txt README.md exe/pax] + Dir["libexec/pax*"]
  spec.bindir = "exe"
  spec.executables = ["pax"]
end
