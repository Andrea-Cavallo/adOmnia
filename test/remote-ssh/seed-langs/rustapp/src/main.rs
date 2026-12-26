//! Fixture project for the Remote SSH language tests (P6).

fn greet(who: &str) -> String {
    format!("hello {who}")
}

fn main() {
    println!("{}", greet("remote"));
}

#[cfg(test)]
mod tests {
    use super::greet;

    #[test]
    fn greets() {
        assert_eq!(greet("remote"), "hello remote");
    }
}
