package com.acme.funding;

import org.apache.camel.builder.RouteBuilder;

public class FundingRoute extends RouteBuilder {
    @Override
    public void configure() {
        rest("/funding").post().to("direct:funding");

        from("direct:funding")
            .routeId("funding")
            .bean("fundingValidator", "validate")
            .choice()
                .when(simple("${body.amount} > 1000"))
                    .to("{{funding.save}}")
                .otherwise()
                    .toD("direct:${header.channel}")
            .end()
            .to("kafka:{{funding.topic}}")
            .to("direct:{{funding.missing}}");

        from("{{funding.save}}")
            .routeId("save")
            .log("saved");
    }
}
