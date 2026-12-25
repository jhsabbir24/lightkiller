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
	"installAsk":     {"LightKiller এই পিসিতে ইনস্টল করবেন?\nডেভেলপার: Sabbir\n\nঅ্যাডমিন পাসওয়ার্ড লাগবে না। পরে Windows Settings > Apps থেকে মুছে ফেলা যাবে।", "Install LightKiller on this PC?\nDeveloped by Sabbir\n\nNo admin password is needed. You can remove it later from Windows Settings > Apps."},
	"installFail":    {"ইনস্টল করা যায়নি:\n", "Could not install:\n"},
	"reopenTitle":    {"কাজ শেষ করতে {b} আবার খুলুন", "Reopen {b} to finish"},
	"reopenText":     {"ট্যাবগুলো ফিরে আসবে। এখানে ক্লিক করুন।", "Your tabs come back. Click here."},
	"reopenAsk":      {"{b} বন্ধ হয়ে আবার খুলবে, আপনার ট্যাবসহ।\n\nআগে অসমাপ্ত লেখা সেভ করুন আর ডাউনলোড শেষ হতে দিন। ইনকগনিটো জানালা ফিরে আসবে না।", "{b} closes and opens again with your tabs.\n\nFirst save anything you are typing and let downloads finish. Incognito windows do not come back."},
	"reopenFail":     {"{b} বন্ধ হয়নি। নিজে একবার বন্ধ করে আবার খুলুন।", "{b} did not close. Please close it yourself and open it again."},
	"uninstallAsk":   {"LightKiller মুছে ফেলবেন? আপনার সেটিংসও মুছে যাবে।", "Remove LightKiller? Your settings will be removed too."},
	"uninstallOpen":  {"এই ব্রাউজারগুলোর পাতা আবার আলো করতে এগুলো একবার বন্ধ হয়ে ট্যাবসহ খুলবে। আগে অসমাপ্ত লেখা সেভ করুন:\n", "These browsers close and open again with your tabs, so their pages go back to light. First save anything you are typing:\n"},
	"needWebView":    {"সেটিংস জানালা খুলতে Microsoft Edge WebView2 Runtime লাগে। ডাউনলোডের পাতা খুলব?", "The settings window needs the Microsoft Edge WebView2 Runtime. Open the download page?"},
}

func text(lang, key string) string {
	t := texts[key]
	if lang == "en" {
		return t[1]
	}
	return t[0]
}
