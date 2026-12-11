# Published at https://github.com/gmezo-ux/homebrew-tap (Casks/netbirdwatcher.rb).
# On each release: bump version and set sha256 from the release SHA256SUMS.txt.
cask "netbirdwatcher" do
  version "0.1.2"
  sha256 "d231967cd94212011b2aa7c84dbe81f1ae91856a42f6508cdeb3c86db164e281"

  url "https://github.com/gmezo-ux/netbirdwatcher/releases/download/v#{version}/NetbirdWatcher-#{version}.dmg"
  name "NetbirdWatcher"
  desc "Reminds you before your NetBird VPN session expires"
  homepage "https://github.com/gmezo-ux/netbirdwatcher"

  depends_on macos: :ventura

  app "NetbirdWatcher.app"
  binary "#{appdir}/NetbirdWatcher.app/Contents/MacOS/netbirdwatcher"

  uninstall launchctl: "app.netbirdwatcher.agent",
            quit:      "app.netbirdwatcher"

  zap trash: [
    "~/Library/Application Support/netbirdwatcher",
    "~/Library/Caches/netbirdwatcher",
    "~/Library/LaunchAgents/app.netbirdwatcher.agent.plist",
  ]

  caveats <<~EOS
    NetbirdWatcher is not yet signed with an Apple Developer ID, so macOS
    blocks the first launch (including running `netbirdwatcher` in Terminal).
    When the "could not verify" warning appears, click "Done" (NOT "Move to Trash"),
    then open System Settings > Privacy & Security and click "Open Anyway".
  EOS
end
