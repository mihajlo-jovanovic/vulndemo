package com.example.vulndemo.config;

import com.example.vulndemo.model.Report;
import com.example.vulndemo.repo.ReportRepository;
import org.springframework.boot.CommandLineRunner;
import org.springframework.stereotype.Component;

@Component
public class DataInitializer implements CommandLineRunner {
    private final ReportRepository repo;

    public DataInitializer(ReportRepository repo) { this.repo = repo; }

    @Override
    public void run(String... args) {
        repo.save(new Report(1L, "tenantA", "Q1 Financials"));
        repo.save(new Report(2L, "tenantB", "Q1 Competitor Analysis"));
    }
}
