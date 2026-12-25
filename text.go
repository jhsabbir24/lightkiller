package main

// Texts shown outside the settings window: tray, notifications, installer.
var texts = map[string][2]string{
	"tipOn":          {"LightKiller: চালু", "LightKiller: on"},
	"tipOff":         {"LightKiller: বন্ধ", "LightKiller: off"},
	"menuOn":         {"ডার্ক মোড চালু\tCtrl+Alt+D", "Dark mode on\tCtrl+Alt+D"},
	"menuResume":     {"এখনই আবার চালু করুন", "Resume now"},
	"menuPause30":    {"৩০ মিনিটের জন্য থামান", "Pause for 30 minutes"},
	"menuPause120":   {"২ ঘণ্টার জন্য থামান", "Pause for 2 hours"},
	"menuSettings":   {"সেটিংস", "Settings"},
	"menuQuit":       {"অ্যাপ বন্ধ করুন", "Quit"},
	"theme_charcoal": {"ছাই", "Charcoal"},
	"theme_coffee":   {"কফি", "Coffee"},
	"theme_navy":     {"গভীর নীল", "Navy"},
	"theme_forest":   {"বন", "Forest"},
	"theme_plum":     {"বেগুনি", "Plum"},
	"theme_midnight": {"মাঝরাত", "Midnight"},
	"breakTitle":     {"চোখকে একটু বিশ্রাম দিন", "Rest your eyes"},
	"breakText":      {"২০ সেকেন্ড দূরের কিছুর দিকে তাকান, কয়েকবার চোখের পলক ফেলুন।", "Look at something far away for 20 seconds and blink a few times."},
	"installAsk":     {"LightKiller এই পিসিতে ইনস্টল করবেন?\n\nঅ্যাডমিন পাসওয়ার্ড লাগবে না। পরে Windows Settings > Apps থেকে মুছে ফেলা যাবে।", "Install LightKiller on this PC?\n\nNo admin password is needed. You can remove it later from Windows Settings > Apps."},
	"installFail":    {"ইনস্টল করা যায়নি:\n", "Could not install:\n"},
	"uninstallAsk":   {"LightKiller মুছে ফেলবেন? আপনার সেটিংসও মুছে যাবে।", "Remove LightKiller? Your settings will be removed too."},
	"uninstallFlags": {"এই ব্রাউজারগুলো এখন খোলা, তাই এদের ডার্ক পাতার সেটিং আগের মতো করা যায়নি। চাইলে chrome://flags পাতায় \"Auto Dark Mode for Web Contents\" Default করে দিন:\n", "These browsers are open, so their dark page setting could not be put back. You can set \"Auto Dark Mode for Web Contents\" to Default on chrome://flags:\n"},
	"needWebView":    {"সেটিংস জানালা খুলতে Microsoft Edge WebView2 Runtime লাগে। ডাউনলোডের পাতা খুলব?", "The settings window needs the Microsoft Edge WebView2 Runtime. Open the download page?"},
}

func text(lang, key string) string {
	t := texts[key]
	if lang == "en" {
		return t[1]
	}
	return t[0]
}
