# Homebrew cask template. Publish in a tap repo (e.g. homebrew-tap/Casks/netbirdwatcher.rb)
# and update version + sha256 (from SHA256SUMS.txt) on each release.
cask "netbirdwatcher" do
  version "0.1.0"
  sha256 "REPLACE_WITH_DMG_SHA256"

  url "https://github.com/gmezo-ux/netbirdwatcher/releases/download/v#{version}/NetbirdWatcher-#{version}.dmg"
  name "NetbirdWatcher"
  desc "Reminds you before your NetBird VPN session expires"
  homepage "https://github.com/gmezo-ux/netbirdwatcher"

  depends_on macos: ">= :ventura"

  app "NetbirdWatcher.app"
  binary "#{appdir}/NetbirdWatcher.app/Contents/MacOS/netbirdwatcher"

  uninstall launchctl: "app.netbirdwatcher.agent",
            quit:      "app.netbirdwatcher"

  zap trash: [
    "~/Library/Application Support/netbirdwatcher",
    "~/Library/Caches/netbirdwatcher",
    "~/Library/LaunchAgents/app.netbirdwatcher.agent.plist",
  ]
end
