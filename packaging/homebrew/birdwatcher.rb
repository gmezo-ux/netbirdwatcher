# Homebrew cask template. Publish in a tap repo (e.g. homebrew-tap/Casks/birdwatcher.rb)
# and update version + sha256 (from SHA256SUMS.txt) on each release.
cask "birdwatcher" do
  version "0.1.0"
  sha256 "REPLACE_WITH_DMG_SHA256"

  url "https://github.com/birdwatcher-app/birdwatcher/releases/download/v#{version}/Birdwatcher-#{version}.dmg"
  name "Birdwatcher"
  desc "Reminds you before your NetBird VPN session expires"
  homepage "https://github.com/birdwatcher-app/birdwatcher"

  depends_on macos: ">= :ventura"

  app "Birdwatcher.app"
  binary "#{appdir}/Birdwatcher.app/Contents/MacOS/birdwatcher"

  uninstall launchctl: "app.birdwatcher.agent",
            quit:      "app.birdwatcher"

  zap trash: [
    "~/Library/Application Support/birdwatcher",
    "~/Library/Caches/birdwatcher",
    "~/Library/LaunchAgents/app.birdwatcher.agent.plist",
  ]
end
