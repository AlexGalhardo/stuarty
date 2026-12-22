//! What the connections screen reads. No answer of the server carries a secret (SDD-014).

use serde::Deserialize;

use crate::api::{ApiError, Client};

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Connection {
	pub id: String,
	pub kind: String,
	pub label: String,
	pub endpoint: String,
	pub accepts: Vec<String>,
	pub last_used_at: Option<String>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Provider {
	pub id: String,
	pub name: String,
	pub capabilities: Vec<String>,
	pub credential_kinds: Vec<String>,
	pub default_endpoint: String,
	pub docs_url: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Price {
	pub provider: String,
	pub model: String,
	pub currency: String,
	pub unit: String,
	pub unit_micros: i64,
	pub input_micros_per_mtok: i64,
	pub output_micros_per_mtok: i64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct SignIn {
	pub connection_id: String,
	pub state: String,
	pub account: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Choice {
	pub id: String,
	pub title: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct PostPrice {
	pub currency: String,
	pub post_micros: i64,
	pub link_micros: i64,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Account {
	pub connection_id: String,
	pub network: String,
	pub label: String,
	pub account_title: String,
	pub state: String,
	pub choices: Vec<Choice>,
	pub price: Option<PostPrice>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct Network {
	pub network: String,
	pub name: String,
	pub guide: String,
}

#[derive(Debug, Clone, Default)]
pub struct Data {
	pub connections: Vec<Connection>,
	pub providers: Vec<Provider>,
	pub prices: Vec<Price>,
	pub sign_ins: Vec<SignIn>,
	pub accounts: Vec<Account>,
	pub networks: Vec<Network>,
	/// The path of the server a network sends the person back to.
	pub redirect_path: String,
}

impl Data {
	pub fn provider(&self, id: &str) -> Option<&Provider> {
		self.providers.iter().find(|provider| provider.id == id)
	}

	/// The connections of AI providers, in the order of the providers.
	pub fn ai(&self) -> Vec<(&Provider, &Connection)> {
		self.providers
			.iter()
			.flat_map(|provider| {
				self.connections
					.iter()
					.filter(|connection| connection.kind == provider.id)
					.map(move |connection| (provider, connection))
			})
			.collect()
	}

	/// What is neither an AI provider nor a social account: blog destinations and connectors.
	pub fn others(&self) -> Vec<&Connection> {
		self.connections
			.iter()
			.filter(|connection| {
				self.provider(&connection.kind).is_none()
					&& !self.accounts.iter().any(|a| a.connection_id == connection.id)
			})
			.collect()
	}

	pub fn network_name<'a>(&'a self, id: &'a str) -> &'a str {
		self.networks
			.iter()
			.find(|network| network.network == id)
			.map_or(id, |network| network.name.as_str())
	}
}

pub fn kind_name(kind: &str) -> &str {
	match kind {
		"blog_files" => "Blog: files in a folder",
		"blog_wordpress" => "Blog: WordPress",
		"blog_webhook" => "Blog: your webhook",
		"blog_webhook_local" => "Blog: webhook on this computer",
		"blog_api" => "Blog: read API of Stuarty",
		"google_drive" => "Google Drive",
		"figma" => "Figma",
		"mcp_server" => "MCP server",
		other => other,
	}
}

#[derive(Deserialize)]
struct Connections {
	#[serde(default)]
	connections: Vec<Connection>,
}

#[derive(Deserialize)]
struct Providers {
	#[serde(default)]
	providers: Vec<Provider>,
	#[serde(default)]
	prices: Vec<Price>,
}

#[derive(Deserialize)]
struct SignIns {
	#[serde(default)]
	sign_ins: Vec<SignIn>,
}

#[derive(Deserialize)]
struct Accounts {
	#[serde(default)]
	accounts: Vec<Account>,
}

#[derive(Deserialize)]
struct Networks {
	#[serde(default)]
	networks: Vec<Network>,
	#[serde(default)]
	redirect_path: String,
}

/// Reads only what the server keeps: nothing here asks a provider or a network anything.
pub fn fetch(client: &Client) -> Result<Data, ApiError> {
	let connections: Connections = client.get("/connections")?;
	let providers: Providers = client.get("/providers")?;
	let sign_ins: SignIns = client.get("/providers/sign-ins")?;
	let accounts: Accounts = client.get("/social/accounts")?;
	let networks: Networks = client.get("/social/networks")?;

	Ok(Data {
		connections: connections.connections,
		providers: providers.providers,
		prices: providers.prices,
		sign_ins: sign_ins.sign_ins,
		accounts: accounts.accounts,
		networks: networks.networks,
		redirect_path: networks.redirect_path,
	})
}

/// What a provider or a network sent back to the redirect address.
#[derive(Debug, Default, PartialEq, Eq)]
pub struct Redirect {
	pub state: String,
	pub code: String,
	pub error: String,
	pub client_id: String,
}

/// Reads the address the browser landed on after the consent screen. `None` when it carries no answer.
pub fn read_redirect(address: &str) -> Option<Redirect> {
	let (_, query) = address.trim().split_once('?')?;
	let query = query.split('#').next().unwrap_or_default();
	let mut redirect = Redirect::default();

	for pair in query.split('&') {
		let (name, value) = pair.split_once('=').unwrap_or((pair, ""));
		let value = decode(value);

		match name {
			"state" => redirect.state = value,
			"code" => redirect.code = value,
			"error" => redirect.error = value,
			"client_id" => redirect.client_id = value,
			_ => {}
		}
	}

	(!redirect.state.is_empty() && !(redirect.code.is_empty() && redirect.error.is_empty())).then_some(redirect)
}

/// Undoes the percent-encoding of a query value.
fn decode(value: &str) -> String {
	let mut bytes = value.bytes();
	let mut decoded = Vec::with_capacity(value.len());

	while let Some(byte) = bytes.next() {
		match byte {
			b'+' => decoded.push(b' '),
			b'%' => {
				let digits = [bytes.next(), bytes.next()];
				let pair = match digits {
					[Some(high), Some(low)] => std::str::from_utf8(&[high, low])
						.ok()
						.and_then(|hex| u8::from_str_radix(hex, 16).ok()),
					_ => None,
				};

				match pair {
					Some(byte) => decoded.push(byte),
					None => decoded.push(b'%'),
				}
			}
			other => decoded.push(other),
		}
	}

	String::from_utf8_lossy(&decoded).into_owned()
}

#[cfg(test)]
mod tests {
	use super::*;

	#[test]
	fn reads_the_answer_in_a_pasted_address() {
		let read = read_redirect(" http://127.0.0.1:7878/social/callback?state=s1&code=4%2F0Ab%3D&scope=a+b#x ");
		assert_eq!(
			read,
			Some(Redirect {
				state: "s1".to_owned(),
				code: "4/0Ab=".to_owned(),
				..Redirect::default()
			})
		);
		assert_eq!(
			read_redirect("http://x/auth/callback?error=access_denied&state=s2").map(|r| r.error),
			Some("access_denied".to_owned())
		);
		assert_eq!(read_redirect("http://x/auth/callback?state=s2"), None);
		assert_eq!(read_redirect("just a code"), None);
		assert_eq!(decode("%zz%"), "%%");
	}
}
