async function updateUserStatus(e) {
	e.preventDefault()
	const data = {
		lockout: !document.getElementById("can_login").checked,
		new_name: document.getElementById("manage_change_name").value,
		force_username_change: document.getElementById("must_change_uname").checked,
	}

	const rez = await bundled.postCall(`/user/byID/${USER_ID}/moderation/manage`, data)
	if(rez.status == "error") {
		bundled.apiToast(rez)
		return
	}
	window.location.assign(`/profile/${data.new_name}`);
}

async function deauthAll() {
	const rez = await bundled.postCall(`/user/byID/${USER_ID}/deauthAll`, {})
	if(rez.status == "error") {
		bundled.apiToast(rez)
		return
	}
	bundled.apiToast(rez)
}

async function resetPassword() {
	if(!(await bundled.confirm(bundled.getText("user_manage.reset_password_confirm")))) {
		return
	}
	const rez = await bundled.postCall(`/user/byID/${USER_ID}/moderation/refreshPassword`, {})
	if(rez.status == "error") {
		bundled.apiToast(rez)
		return
	}
	const output = document.getElementById("new_password")
	output.querySelector("code").textContent = rez.data
	output.classList.remove("hidden")
}

document.getElementById("managerUserForm").addEventListener("submit", updateUserStatus);
