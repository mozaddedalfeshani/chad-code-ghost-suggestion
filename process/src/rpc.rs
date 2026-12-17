// LSP-style framing: `Content-Length: N\r\n\r\n` then N bytes of JSON.

use std::io::{self, BufRead, Write};

use serde_json::Value;

/// Next message body, or `None` when Chad closed stdin. Headers without a length are skipped.
pub fn read_message(reader: &mut impl BufRead) -> io::Result<Option<String>> {
    loop {
        let mut length: Option<usize> = None;
        loop {
            let mut header = String::new();
            if reader.read_line(&mut header)? == 0 {
                return Ok(None);
            }
            let header = header.trim();
            if header.is_empty() {
                break;
            }
            if let Some((name, value)) = header.split_once(':') {
                if name.trim().eq_ignore_ascii_case("content-length") {
                    length = value.trim().parse().ok();
                }
            }
        }
        let Some(length) = length else { continue };
        let mut body = vec![0; length];
        reader.read_exact(&mut body)?;
        return Ok(Some(String::from_utf8_lossy(&body).into_owned()));
    }
}

pub fn write_message(writer: &mut impl Write, message: &Value) -> io::Result<()> {
    let body = message.to_string();
    write!(writer, "Content-Length: {}\r\n\r\n{body}", body.len())?;
    writer.flush()
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn reads_framed_messages_one_by_one() {
        let input = "Content-Length: 2\r\n\r\n{}content-length: 8\r\n\r\n[1,\"é\"]";
        let mut reader = io::Cursor::new(input.as_bytes());
        assert_eq!(read_message(&mut reader).unwrap().as_deref(), Some("{}"));
        assert_eq!(read_message(&mut reader).unwrap().as_deref(), Some("[1,\"é\"]"));
        assert_eq!(read_message(&mut reader).unwrap(), None);
    }

    #[test]
    fn skips_a_header_block_without_a_length() {
        let input = "X-Other: 1\r\n\r\nContent-Length: 2\r\n\r\n{}";
        let mut reader = io::Cursor::new(input.as_bytes());
        assert_eq!(read_message(&mut reader).unwrap().as_deref(), Some("{}"));
    }

    #[test]
    fn writes_the_length_in_bytes() {
        let mut out = Vec::new();
        write_message(&mut out, &json!("é")).unwrap();
        assert_eq!(String::from_utf8(out).unwrap(), "Content-Length: 4\r\n\r\n\"é\"");
    }
}
