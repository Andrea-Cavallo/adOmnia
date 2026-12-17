package demo;

import org.apache.camel.builder.RouteBuilder;

public class FundingRoute extends RouteBuilder {
    @Override
    public void configure() {
        from("timer:funding?period=2000")
            .routeId("funding")
            .setBody(constant("{\"amount\": 1500, \"currency\": \"EUR\"}"))
            .setHeader("Authorization", constant("Bearer secret-token"))
            .setHeader("channel", constant("web"))
            .process(exchange -> exchange.getMessage().setHeader("validated", true))
            .to("direct:save");

        from("direct:save")
            .routeId("save")
            .log("saved ${body}");
    }
}
